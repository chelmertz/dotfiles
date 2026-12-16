package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// countingOrigin is a bare origin whose every upload-pack - one per ls-remote
// and one per fetch - appends a line to a log, so a test can count how often
// git-freshen went to the remote.
func countingOrigin(t *testing.T) (home, origin, seed, log string) {
	t.Helper()
	isolate(t)
	home = t.TempDir()
	origin, seed, log = filepath.Join(home, "origin.git"), filepath.Join(home, "seed"), filepath.Join(home, "uploads")
	gitT(t, home, "init", "-q", "--bare", origin)
	gitT(t, home, "clone", "-q", origin, seed)
	gitT(t, seed, "commit", "-q", "--allow-empty", "-m", "base")
	gitT(t, seed, "push", "-q", "origin", "main")
	shim := filepath.Join(home, "upload-pack")
	if err := os.WriteFile(shim, []byte("#!/bin/sh\necho x >> "+log+"\nexec git upload-pack \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return home, origin, seed, log
}

func cloneVia(t *testing.T, home, origin, name string) string {
	t.Helper()
	dir := filepath.Join(home, "roots", name)
	gitT(t, home, "clone", "-q", origin, dir)
	gitT(t, dir, "config", "remote.origin.uploadpack", filepath.Join(home, "upload-pack"))
	return dir
}

func uploads(t *testing.T, log string) int {
	t.Helper()
	b, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), "x")
}

// Before this, every checkout ran `fetch --all` hourly: 46 clones of one
// repository meant 46 negotiations and 46 downloads of every branch. Clones
// sharing a URL now share one ls-remote, and a clone fetches only when a
// branch it tracks moved.
func TestSyncAsksEachRemoteOnceAndFetchesOnlyWhatMoved(t *testing.T) {
	home, origin, seed, log := countingOrigin(t)
	a, b := cloneVia(t, home, origin, "a"), cloneVia(t, home, origin, "b")
	cfg := config{home: home, now: time.Now(), timeout: 30 * time.Second}

	cfg.all([]string{a, b}, 2)
	if n := uploads(t, log); n != 1 {
		t.Fatalf("nothing moved: want 1 upload-pack (one ls-remote for both clones), got %d", n)
	}

	// A colleague's branch appears and main moves.
	gitT(t, seed, "commit", "-q", "--allow-empty", "-m", "upstream-1")
	gitT(t, seed, "push", "-q", "origin", "main")
	gitT(t, seed, "push", "-q", "origin", "main:colleague")
	recs := cfg.all([]string{a, b}, 2)
	if n := uploads(t, log); n != 1+1+2 {
		t.Fatalf("main moved: want one ls-remote and one fetch per clone (4 total), got %d", n)
	}
	for _, dir := range []string{a, b} {
		if r := recs[cfg.rel(dir)]; r.status != "fast-forwarded" {
			t.Errorf("%s: %+v", dir, r)
		}
		if _, ok := gitq(dir, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/colleague"); ok {
			t.Errorf("%s fetched a branch nothing here tracks", dir)
		}
	}
}

// A clone nobody has used is checked once a day, not hourly; the check it
// does get is a full one.
func TestIdleCloneIsCheckedDaily(t *testing.T) {
	home, origin, _, log := countingOrigin(t)
	dir := cloneVia(t, home, origin, "a")
	later := time.Now().Add(activeWithin + 24*time.Hour)
	at := func(d time.Duration) record {
		return config{home: home, now: later.Add(d), timeout: 30 * time.Second}.all([]string{dir}, 1)[strings.TrimPrefix(dir, home+"/")]
	}
	if r := at(0); r.status != "current" || uploads(t, log) != 1 {
		t.Fatalf("never checked: want a check, got %+v after %d uploads", r, uploads(t, log))
	}
	if r := at(time.Hour); r.status != "idle" || uploads(t, log) != 1 {
		t.Fatalf("checked an hour ago: want idle and no network, got %+v after %d uploads", r, uploads(t, log))
	}
	if r := at(idleCheckEvery + time.Hour); r.status != "current" || uploads(t, log) != 2 {
		t.Fatalf("checked a day ago: want a check, got %+v after %d uploads", r, uploads(t, log))
	}
}

// git-freshen's own fast-forward writes the HEAD reflog too; counting it as
// use would keep every clone of a busy repository on the hourly schedule
// forever.
func TestOwnFastForwardIsNotUse(t *testing.T) {
	home, origin, seed, _ := countingOrigin(t)
	old := "2020-01-01T00:00:00Z"
	dir := cloneVia(t, home, origin, "a")
	// git clone dates its reflog entry now whatever GIT_COMMITTER_DATE says,
	// so the clone is aged by rewriting the entry's timestamp.
	logs := filepath.Join(dir, ".git", "logs", "HEAD")
	b, err := os.ReadFile(logs)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logs, regexp.MustCompile(`> \d+ `).ReplaceAll(b, []byte("> 1577836800 ")), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, seed, "commit", "-q", "--allow-empty", "-m", "upstream-1")
	gitT(t, seed, "push", "-q", "origin", "main")
	if r := (config{home: home, now: time.Now(), timeout: 30 * time.Second}).all([]string{dir}, 1)["roots/a"]; r.status != "fast-forwarded" {
		t.Fatalf("fixture: %+v", r)
	}
	got, ok := lastUse(dir)
	if want, _ := time.Parse(time.RFC3339, old); !ok || !got.Equal(want) {
		t.Fatalf("lastUse = %v %v, want the clone's %v\n%s", got, ok, want, git(dir, "log", "-g", "--date=unix", "--format=%gd %gs", "HEAD"))
	}
}

// A remote that no longer exists fails every time; an idle clone pointing at
// one is asked once a day, not every hour.
func TestIdleFailingRemoteIsRetriedDaily(t *testing.T) {
	home, origin, _, _ := countingOrigin(t)
	dir := cloneVia(t, home, origin, "a")
	gitT(t, dir, "remote", "set-url", "origin", filepath.Join(home, "deleted"))
	later := time.Now().Add(activeWithin + 24*time.Hour)
	at := func(d time.Duration) record {
		return config{home: home, now: later.Add(d), timeout: 30 * time.Second}.all([]string{dir}, 1)["roots/a"]
	}
	if r := at(0); r.fetch != "failed" {
		t.Fatalf("first check: %+v", r)
	}
	if r := at(time.Hour); r.status != "idle" {
		t.Fatalf("an hour later: want idle, got %+v", r)
	}
}

// A dying index-pack leaves tmp_pack_* behind and git cleans it only in gc;
// webapp held 2079 of them, 15G. Old ones go, a fresh one may belong to a
// fetch in progress and stays.
func TestStaleTmpPacksAreRemoved(t *testing.T) {
	home, origin, _, _ := countingOrigin(t)
	dir := cloneVia(t, home, origin, "a")
	pack := filepath.Join(dir, ".git", "objects", "pack")
	stale, fresh := filepath.Join(pack, "tmp_pack_old"), filepath.Join(pack, "tmp_pack_new")
	for _, p := range []string{stale, fresh} {
		write(t, p)
	}
	old := time.Now().Add(-tmpStaleAfter - time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	(config{home: home, now: time.Now(), timeout: 30 * time.Second, dryRun: true}).all([]string{dir}, 1)
	if !exists(stale) {
		t.Fatal("dry run removed a file")
	}
	(config{home: home, now: time.Now(), timeout: 30 * time.Second}).all([]string{dir}, 1)
	if exists(stale) || !exists(fresh) {
		t.Fatalf("stale left: %v, fresh removed: %v", exists(stale), !exists(fresh))
	}
}

// The webapp failure, reproduced: the clone advertises a commit whose blob it
// has lost, the server sends a thin pack deltified against that blob, and
// index-pack cannot resolve it. A plain fetch fails the same way every time;
// one --refetch repairs the clone, and a failed repair is not retried hourly.
func TestUnresolvableDeltaIsRepairedByRefetch(t *testing.T) {
	home, origin, seed, log := countingOrigin(t)
	dir := cloneVia(t, home, origin, "a")
	body := strings.Repeat("line of text that compresses into a delta\n", 200)
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "add", "big.txt")
	gitT(t, dir, "commit", "-q", "-m", "big")
	gitT(t, dir, "push", "-q", "origin", "main")
	blob := gitOut(t, dir, "rev-parse", "HEAD:big.txt")
	gitT(t, seed, "pull", "-q", "origin", "main")
	if err := os.WriteFile(filepath.Join(seed, "big.txt"), []byte(body+"one more line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitT(t, seed, "commit", "-q", "-am", "grow")
	gitT(t, seed, "push", "-q", "origin", "main")
	if err := os.Remove(filepath.Join(dir, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatalf("fixture: the blob should be loose: %v", err)
	}
	if err := exec.Command("git", "-C", dir, "fetch", "-q", "origin").Run(); err == nil {
		t.Fatal("fixture: a plain fetch should fail on the missing delta base")
	}
	_ = uploads(t, log)

	cfg := config{home: home, now: time.Now(), timeout: 30 * time.Second}
	ok, why := cfg.sync(dir, &remotes{})
	if !ok {
		t.Fatalf("refetch should have repaired it: %s", why)
	}
	if got, want := gitOut(t, dir, "rev-parse", "origin/main"), gitOut(t, origin, "rev-parse", "main"); got != want {
		t.Fatalf("origin/main %s, want %s", got, want)
	}
	if !exists(filepath.Join(dir, ".git", refetchFile)) {
		t.Fatal("the repair was not recorded")
	}
}

func TestComplaintPicksTheFatalLine(t *testing.T) {
	err := exec.Command("sh", "-c", "echo 'remote: noise' >&2; echo 'fatal: pack has 1 unresolved delta' >&2; exit 128").Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatal(err)
	}
	ee.Stderr = []byte("remote: noise\nfatal: pack has 1 unresolved delta\n")
	if got := complaint(ee); got != "fatal: pack has 1 unresolved delta" {
		t.Fatalf("%q", got)
	}
	if !brokenPack(complaint(ee)) {
		t.Fatal("not recognised as a broken pack")
	}
}
