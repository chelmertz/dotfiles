package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWikiAutoMarker(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"personal/notes", "m/work", "personal/My_Notes"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(root, "personal/notes", ".wiki-auto")
	if on, err := wikiAuto(root, "personal/notes"); on || err != nil {
		t.Fatalf("fresh project: %v %v", on, err)
	}
	if err := setWikiAuto(root, "personal/notes", true); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Lstat(marker); err != nil || !st.Mode().IsRegular() {
		t.Fatalf("marker: %v", err)
	}
	if on, _ := wikiAuto(root, "personal/notes"); !on {
		t.Fatal("on after enrolling")
	}
	if err := setWikiAuto(root, "personal/notes", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Fatalf("marker left: %v", err)
	}
	if err := setWikiAuto(root, "personal/notes", false); err != nil {
		t.Fatalf("off twice: %v", err)
	}
	// A link is not a marker: the worker reads only plain files either.
	if err := os.Symlink("/etc/hostname", marker); err != nil {
		t.Fatal(err)
	}
	if on, _ := wikiAuto(root, "personal/notes"); on {
		t.Fatal("a symlinked marker reads as on")
	}
	// Work projects, missing ones, names the worker refuses and links into
	// another folder are never enrolled.
	if err := os.Symlink(filepath.Join(root, "m/work"), filepath.Join(root, "personal/linked")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"m/work", "personal/missing", "personal/../m/work", "personal", "personal/My_Notes", "personal/linked"} {
		if err := setWikiAuto(root, p, true); err == nil {
			t.Errorf("%s enrolled", p)
		}
	}
	if _, err := os.Lstat(filepath.Join(root, "m/work", ".wiki-auto")); !os.IsNotExist(err) {
		t.Fatal("work project got a marker")
	}
}

// wiki/src/worker.rs reads the same name (MARKER); pinned to the literal so a
// one-sided rename fails here.
func TestWikiAutoMarkerIsTheContractWithTheWorker(t *testing.T) {
	if wikiAutoMarker != ".wiki-auto" {
		t.Fatal(wikiAutoMarker)
	}
}

func TestWikiAutoVerbOnlyForPersonal(t *testing.T) {
	personal := verbTexts(verbRows(Project{Path: "personal/a", Name: "a"}))
	if personal[len(personal)-1] != "wiki auto-ingest" {
		t.Fatalf("%v", personal)
	}
	if work := verbTexts(verbRows(Project{Path: "m/a", Name: "a"})); reflect.DeepEqual(work, personal) {
		t.Fatalf("work project offered wiki auto-ingest: %v", work)
	}
	if got := wikiAutoRows(); got[0].arg != "off" || got[1].arg != "on" {
		t.Fatalf("%+v", got)
	}
	// Asked only for personal/; the picker is a stub, never rofi.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "personal/p"), 0o755); err != nil {
		t.Fatal(err)
	}
	asked := 0
	yes := func() (verbRow, bool, error) { asked++; return wikiAutoRows()[1], true, nil }
	if err := askWikiAutoWith(root, "m/x", yes); err != nil || asked != 0 {
		t.Fatalf("work project asked: %v %d", err, asked)
	}
	if err := askWikiAutoWith(root, "personal/p", yes); err != nil || asked != 1 {
		t.Fatalf("personal project: %v %d", err, asked)
	}
	if on, _ := wikiAuto(root, "personal/p"); !on {
		t.Fatal("yes did not enrol")
	}
}
