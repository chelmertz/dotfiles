package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// The state graph elly draws in a row's panel, with the row's StateKey lit
// (DECISIONS 2026-12-06; design 2026-12-06-state-graph-in-elly-design.md).
// It is the drawing `claude-review states` makes, from statesPageData: one
// layout, so the panel cannot show a state or a move the code lacks. elly
// keeps no model of these states.

// elly's limits on a graph (internal/server/graph.go there, which pins the
// same literals): TestStateGraphFitsEllysLimits keeps the drawing inside
// them, or elly would refuse it.
const (
	ellyGraphBoxes  = 32
	ellyGraphKinds  = 16
	ellyGraphArrows = 128
	ellyGraphCoord  = 4000
	ellyGraphName   = 80
	ellyGraphLabel  = 200
	ellyStateKey    = 64
	// graphTTL is under elly's 24 h cap; any keyed row re-sends the graph
	// once per process, so a working tick keeps it fresh.
	graphTTL = 23 * time.Hour
)

type graphKind struct {
	Name string `json:"name"`
	Key  string `json:"key"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
}

type graphBox struct {
	Name   string      `json:"name"`
	Title  string      `json:"title"`
	X      int         `json:"x"`
	Y      int         `json:"y"`
	W      int         `json:"w"`
	H      int         `json:"h"`
	Pseudo bool        `json:"pseudo"`
	Kinds  []graphKind `json:"kinds"`
}

type graphArrow struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	LX    int    `json:"lx"`
	LY    int    `json:"ly"`
}

type stateGraphDoc struct {
	Boxes  []graphBox   `json:"boxes"`
	Arrows []graphArrow `json:"arrows"`
}

// stateGraph is the states page's drawing as elly takes it. A box without
// kinds is keyed by its name (idle), each kind by its state's name
// (awaiting{question}); the pseudo box of decide has no key. Paths are
// spaced ("M 230 44 C …"), the one form elly parses.
func stateGraph() stateGraphDoc {
	d := statesPageData(nil, nil)
	var g stateGraphDoc
	for _, b := range d.Boxes {
		gb := graphBox{Name: b.Name, Title: b.Name, X: b.X, Y: b.Y, W: boxW, H: b.H, Pseudo: b.Pseudo, Kinds: []graphKind{}}
		for _, k := range b.Kinds {
			gb.Kinds = append(gb.Kinds, graphKind{Name: k.Name, Key: stateKey{State(b.Name), k.Name}.name(), X: k.X, Y: k.Y})
		}
		g.Boxes = append(g.Boxes, gb)
	}
	for _, a := range d.Arrows {
		path := strings.Replace(strings.Replace(a.Path, "M", "M ", 1), " C", " C ", 1)
		g.Arrows = append(g.Arrows, graphArrow{Path: path, Label: a.Label, LX: a.LX, LY: a.LY})
	}
	return g
}

// graphKeys is every key the graph lights.
func (g stateGraphDoc) keys() []string {
	var out []string
	for _, b := range g.Boxes {
		if !b.Pseudo && len(b.Kinds) == 0 {
			out = append(out, b.Name)
		}
		for _, k := range b.Kinds {
			out = append(out, k.Key)
		}
	}
	return out
}

// PutGraph sends the state graph.
func (e Elly) PutGraph(now time.Time) error {
	body, err := json.Marshal(struct {
		stateGraphDoc
		ExpiresAt string `json:"expiresAt"`
	}{stateGraph(), now.Add(graphTTL).UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	return e.send(http.MethodPut, e.Base+"/api/v0/sources/"+annotationSource+"/graph", body)
}

// graphSent records, per elly address, whether this process's graph PUT was
// taken. A row carries its stateKey only after it was: an elly without the
// graph route (an older build, a rollback) refuses that field, and a row it
// refuses comes down and notifies (flow.go's hidden).
var graphSent = struct {
	sync.Mutex
	tried map[string]bool
	ok    map[string]bool
}{tried: map[string]bool{}, ok: map[string]bool{}}

// graphTaken sends the graph once per process and elly address and says
// whether elly took it. A failure is never an error to the caller: the row
// goes out without its key.
func (e Elly) graphTaken() bool {
	graphSent.Lock()
	defer graphSent.Unlock()
	if !graphSent.tried[e.Base] {
		graphSent.tried[e.Base] = true
		graphSent.ok[e.Base] = e.PutGraph(time.Now()) == nil
	}
	return graphSent.ok[e.Base]
}
