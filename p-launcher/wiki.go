package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// wikiSlug is the project names `wiki worker` takes: lowercase words joined
// by '-' (valid_page_path in wiki/src/ingest.rs). Enrolling any other name
// would leave a project the worker refuses every day.
var wikiSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// wikiAutoMarker enrols a personal project in the daily unattended wiki
// ingest. `wiki worker` reads it (wiki/src/worker.rs, MARKER); only its
// presence counts, and only as a plain file.
const wikiAutoMarker = ".wiki-auto"

// wikiAutoNamespace is the only namespace the worker takes: work projects
// stay hand-run until the employer has answered.
const wikiAutoNamespace = "personal"

func wikiAutoFile(root, path string) (string, error) {
	seg := strings.Split(path, "/")
	if len(seg) != 2 || seg[0] != wikiAutoNamespace || !wikiSlug.MatchString(seg[1]) {
		return "", fmt.Errorf("wiki auto-ingest is for %s/<lowercase-name> projects only, got %q", wikiAutoNamespace, path)
	}
	dir := filepath.Join(root, path)
	// Lstat: the worker never follows a linked project, so neither does this.
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("no project folder %s (a link is not one)", dir)
	}
	return filepath.Join(dir, wikiAutoMarker), nil
}

// wikiAuto reports whether the project is enrolled.
func wikiAuto(root, path string) (bool, error) {
	f, err := wikiAutoFile(root, path)
	if err != nil {
		return false, err
	}
	st, err := os.Lstat(f)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && st.Mode().IsRegular(), err
}

// setWikiAuto enrols the project or takes it out.
func setWikiAuto(root, path string, on bool) error {
	f, err := wikiAutoFile(root, path)
	if err != nil {
		return err
	}
	if on {
		return os.WriteFile(f, []byte("The daily wiki ingest takes this project. Off: p-launcher wiki-auto "+path+" off\n"), 0o644)
	}
	if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// wikiAutoRows answer "should the daily wiki ingest take this project?".
func wikiAutoRows() []verbRow {
	return []verbRow{{"no, by hand only", verbWikiAuto, "off", "describe"}, {"yes, ingest daily when its notes change", verbWikiAuto, "on", "describe"}}
}

// askWikiAuto asks once, right after a personal project is created; a
// cancelled picker leaves it out. Other namespaces are never asked.
func askWikiAuto(root, path, toggleKey string, icons map[string]string) error {
	return askWikiAutoWith(root, path, func() (verbRow, bool, error) {
		return pickVerb("wiki: auto-ingest "+path+"?", toggleKey, wikiAutoRows(), icons)
	})
}

// askWikiAutoWith takes the picker, so tests never start rofi on the desktop.
func askWikiAutoWith(root, path string, pick func() (verbRow, bool, error)) error {
	if !strings.HasPrefix(path, wikiAutoNamespace+"/") {
		return nil
	}
	v, ok, err := pick()
	if err != nil || !ok {
		return err
	}
	return setWikiAuto(root, path, v.arg == "on")
}
