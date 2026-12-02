package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateTickMatrix = flag.Bool("update-tick-matrix", false, "rewrite testdata/tick-matrix.txt from TestTickMatrixMatchesItsFixture")

// tickIncoming is one change elly reports on a PR accepted at head h0 on
// main.
type tickIncoming struct {
	name string
	base string // the PR's base on GitHub now
	pr   func(*EllyPR)
}

var tickIncomings = []tickIncoming{
	{"request", "main", func(p *EllyPR) { p.HeadRefOid = "h0"; p.Asked = askedAs(askedRequested) }},
	{"replies", "main", func(p *EllyPR) { p.HeadRefOid = "h0"; p.ThreadsActionable = 2 }},
	{"push", "main", func(p *EllyPR) { p.HeadRefOid = "h1" }},
	{"push+request", "main", func(p *EllyPR) { p.HeadRefOid = "h1"; p.Asked = askedAs(askedRequested) }},
	{"retarget+push", "release", func(p *EllyPR) { p.HeadRefOid = "h1" }},
	{"retarget+request", "release", func(p *EllyPR) { p.HeadRefOid = "h1"; p.Asked = askedAs(askedRequested) }},
}

// tickMatrixStates is every stored state a PR can be in when a change
// arrives: none, each variant, and the legacy fresh-look hold.
func tickMatrixStates() []struct {
	name string
	st   *PRState
} {
	out := []struct {
		name string
		st   *PRState
	}{{"(none)", nil}}
	for _, v := range allVariants {
		s := untyped(Typed{V: v, Head: "h0"})
		out = append(out, struct {
			name string
			st   *PRState
		}{describeKey(s), &s})
	}
	legacy := PRState{State: stHeld, Kind: kindFreshLegacy, Head: "h0"}
	return append(out, struct {
		name string
		st   *PRState
	}{"held{fresh_look} (stored before 2026-12-03)", &legacy})
}

func describeKey(s PRState) string {
	k := string(s.State)
	if s.Kind != "" {
		k += "{" + s.Kind + "}"
	}
	if s.Detail != "" {
		k += " " + s.Detail
	}
	return k
}

// The golden answer to "what does a tick do when this change arrives on a
// PR in this state": whether a round starts, the state it leaves, and the
// row elly shows. Rerun with -args -update-tick-matrix and read the diff
// when a change to tick or the state machine is meant to move a cell.
func TestTickMatrixMatchesItsFixture(t *testing.T) {
	var b strings.Builder
	cells := map[[2]string]string{}
	b.WriteString("# stored state | incoming | round started | state after | elly row\n")
	for _, st := range tickMatrixStates() {
		for _, in := range tickIncomings {
			w := newTickWorld(t)
			pr := w.accept(t, 42)
			if st.st != nil {
				if err := w.h.ledger.SetPRState(pr, *st.st); err != nil {
					t.Fatal(err)
				}
			}
			w.gh.base = in.base
			w.elly.prs = []EllyPR{ellyPR(in.pr)}
			started, after, row := "no", "", ""
			if err := w.h.tick(); err != nil {
				after = "tick error: " + err.Error()
			} else {
				if len(w.started) > 0 {
					started = "yes"
				}
				s, ok, err := w.h.ledger.PRState(pr)
				switch {
				case err != nil:
					after = "unreadable: " + err.Error()
				case !ok:
					after = "(none)"
				default:
					after = describeKey(s)
				}
				if a, ok := w.elly.put[pr.URL()]; ok {
					row = string(a.State)
					if a.Note != "" {
						row += ": " + a.Note
					}
				}
			}
			cells[[2]string{st.name, in.name}] = started + " | " + after + " | " + row
			fmt.Fprintf(&b, "%s | %s | %s | %s | %s\n", st.name, in.name, started, after, row)
		}
	}
	// A new base is no reason to treat a PR differently: every round
	// reviews the whole PR. Until 2026-12-03 a retarget held the PR for a
	// click, and stacked PRs sat unreviewed after the one below merged.
	for _, st := range tickMatrixStates() {
		for retarget, same := range map[string]string{"retarget+push": "push", "retarget+request": "push+request"} {
			if r, s := cells[[2]string{st.name, retarget}], cells[[2]string{st.name, same}]; r != s {
				t.Errorf("%s: %s gives %q, %s gives %q", st.name, retarget, r, same, s)
			}
		}
	}
	got := b.String()
	path := filepath.Join("testdata", "tick-matrix.txt")
	if *updateTickMatrix {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path) //nolint:gosec // a fixture in the package
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Error("the tick matrix differs from testdata/tick-matrix.txt; if the change is meant, rerun with -args -update-tick-matrix and read the diff")
	}
}
