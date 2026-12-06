package main

import (
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/chelmertz/dotfiles/claude-review/ids"
)

var updateStateGraph = flag.Bool("update-state-graph", false, "rewrite testdata/state-graph.json from stateGraph")

// The graph lights exactly the model's states: every allStates name is a
// key, and nothing else is.
func TestStateGraphKeysAreTheStates(t *testing.T) {
	var want []string
	for _, k := range allStates {
		want = append(want, k.name())
	}
	got := stateGraph().keys()
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("graph keys %v, want the states %v", got, want)
	}
}

// Every row render writes carries a key the graph lights, or none when a
// hold or a mention wrote it; a legacy or fallback pair keys the state it
// reads as. A held row never lights a handled state.
func TestEveryRowKeysAStateInTheGraph(t *testing.T) {
	keys := stateGraph().keys()
	pr := PR{Owner: "o", Repo: "r", Number: 1}
	tok, err := ids.ParseToken(strings.Repeat("0", 48))
	if err != nil {
		t.Fatal(err)
	}
	views := []View{{}, {Dismissing: true}, {Token: tok}}
	for _, v := range allVariants {
		s := untyped(Typed{V: v, Head: "0123456789abcdef0123456789abcdef01234567"})
		for _, view := range views {
			a := render(pr, s, view)
			if a.State == "" {
				continue
			}
			if a.StateKey != v.key().name() || !slices.Contains(keys, a.StateKey) {
				t.Errorf("%T: row keyed %q, want %q in the graph", v, a.StateKey, v.key().name())
			}
		}
		for _, h := range []Hold{holdFor(true, ""), holdFor(false, breakerDuplicate), {kind: holdQueued}} {
			a := render(pr, s, View{Hold: h})
			k := v.key()
			if (k.State == stIdle || k.State == stHandled) && a.StateKey != "" {
				t.Errorf("%T under a hold lit %q; the row is the hold's", v, a.StateKey)
			}
		}
		gate := MentionGate{Open: []EllyMention{{Author: "a", Url: "https://github.com/o/r/pull/1#issuecomment-1"}}}
		if a := render(pr, s, View{Mentions: gate}); a.State != "" && v.yieldsToMention() && a.StateKey != "" {
			t.Errorf("%T under a mention lit %q", v, a.StateKey)
		}
	}
	for _, legacy := range []PRState{
		{State: stGoneLegacy},
		{State: stHeld, Kind: kindFreshLegacy},
		{State: stAwaiting, Kind: kindDrafts, Detail: "not a number"},
		{State: "nonsense", Kind: "x"},
	} {
		a := render(pr, legacy, View{})
		if want := typed(legacy).V.key().name(); a.State != "" && (a.StateKey != want || !slices.Contains(keys, a.StateKey)) {
			t.Errorf("%s{%s}: keyed %q, want %q", legacy.State, legacy.Kind, a.StateKey, want)
		}
	}
	if a := startOffer(pr); a.StateKey != "" {
		t.Errorf("the Start offer keyed %q; it has no state", a.StateKey)
	}
}

// elly refuses a graph past its limits, and draws a path only in the form
// it parses; the drawing must stay inside both.
func TestStateGraphFitsEllysLimits(t *testing.T) {
	g := stateGraph()
	if len(g.Boxes) == 0 || len(g.Boxes) > ellyGraphBoxes || len(g.Arrows) > ellyGraphArrows {
		t.Fatalf("%d boxes, %d arrows", len(g.Boxes), len(g.Arrows))
	}
	in := func(v int) bool { return v >= 0 && v <= ellyGraphCoord }
	for _, b := range g.Boxes {
		if !in(b.X) || !in(b.Y) || !in(b.X+b.W) || !in(b.Y+b.H) || len(b.Kinds) > ellyGraphKinds || utf8.RuneCountInString(b.Name) > ellyGraphName {
			t.Errorf("box %+v", b)
		}
		for _, k := range b.Kinds {
			if !in(k.X) || !in(k.Y) || utf8.RuneCountInString(k.Key) > ellyStateKey {
				t.Errorf("kind %+v", k)
			}
		}
	}
	for _, a := range g.Arrows {
		f := strings.Fields(a.Path)
		ok := len(f) == 10 && f[0] == "M" && f[3] == "C"
		for i, s := range f {
			if i == 0 || i == 3 {
				continue
			}
			n, err := strconv.Atoi(s)
			ok = ok && err == nil && in(n)
		}
		if !ok || !in(a.LX) || !in(a.LY) || utf8.RuneCountInString(a.Label) > ellyGraphLabel {
			t.Errorf("arrow %+v", a)
		}
	}
	if ellyGraphBoxes != 32 || ellyGraphKinds != 16 || ellyGraphArrows != 128 || ellyGraphCoord != 4000 || ellyGraphName != 80 || ellyGraphLabel != 200 || ellyStateKey != 64 {
		t.Error("elly's graph limits are pinned in its internal/server/graph.go; change both")
	}
}

// The graph as sent is testdata/state-graph.json, so a change to it shows
// as a diff; elly renders a copy of this file in its own tests. After a
// rule or layout change: go test -run StateGraphMatchesItsFixture . -args -update-state-graph
func TestStateGraphMatchesItsFixture(t *testing.T) {
	b, err := json.MarshalIndent(stateGraph(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	path := filepath.Join("testdata", "state-graph.json")
	if *updateStateGraph {
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path) //nolint:gosec // a fixture in the package
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != string(want) {
		t.Error("the state graph differs from testdata/state-graph.json; if the change is meant, rerun with -args -update-state-graph and read the diff")
	}
}

// A row carries its key only once elly took the graph in this process; an
// elly without the graph route (404) gets rows without the field, which an
// older elly would otherwise refuse and so take the row down.
func TestStateKeyOnlyAfterTheGraphIsTaken(t *testing.T) {
	for _, c := range []struct {
		graphStatus int
		wantKey     bool
	}{{http.StatusNoContent, true}, {http.StatusNotFound, false}} {
		var rows []string
		graphs := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if strings.HasSuffix(r.URL.Path, "/graph") {
				graphs++
				w.WriteHeader(c.graphStatus)
				return
			}
			rows = append(rows, string(b))
			w.WriteHeader(http.StatusNoContent)
		}))
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "tok"), []byte("t"), 0o600); err != nil {
			t.Fatal(err)
		}
		e := Elly{Base: srv.URL, TokenFile: filepath.Join(dir, "tok")}
		a := Annotation{State: stateNeedsYou, Note: "n", StateKey: "awaiting{question}"}
		for range 2 {
			if err := e.Put("https://github.com/o/r/pull/1", a, time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
		srv.Close()
		if graphs != 1 {
			t.Errorf("graph %d: sent %d times, want once per process", c.graphStatus, graphs)
		}
		for _, r := range rows {
			if strings.Contains(r, `"stateKey"`) != c.wantKey {
				t.Errorf("graph %d: row %s", c.graphStatus, r)
			}
		}
	}
}
