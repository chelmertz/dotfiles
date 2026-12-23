package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chelmertz/dotfiles/claude-review/ids"
)

const sidText = "d2cc10f2-04e0-52a1-950a-85c38f166e8c"

var sid = mustSession(sidText)

// mustSession is a session id as Claude Code writes one, read the way this
// tool reads ids from Claude Code's files.
func mustSession(s string) ids.SessionID {
	id, err := ids.ParseSession(s)
	if err != nil {
		panic(err)
	}
	return id
}

func TestSessionExists(t *testing.T) {
	dir := t.TempDir()
	if SessionExists(dir, sid) {
		t.Fatal("empty dir should have no session")
	}
	proj := filepath.Join(dir, "projects", "-home-x-code-widgets")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, sid.String()+".jsonl"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !SessionExists(dir, sid) {
		t.Fatal("should find the transcript in any project folder")
	}
	if SessionExists(dir, forkID) {
		t.Fatal("other id must not match")
	}
}

func writeRoster(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "daemon"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "daemon", "roster.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSessionRunning(t *testing.T) {
	dir := t.TempDir()
	if SessionRunning(dir, sid).PID != 0 {
		t.Fatal("no roster: not running")
	}
	writeRoster(t, dir, "{not json")
	if got := SessionRunning(dir, sid); got.PID != 0 || got.Err == nil {
		t.Fatalf("bad roster: unknown, got %+v", got)
	}

	old := processAlive
	defer func() { processAlive = old }()
	alive := map[int]bool{100: true, 200: false, 0: true} // 0 "alive": kill(0,0) hits the whole process group, so the guard matters
	processAlive = func(pid int) bool { return alive[pid] }

	writeRoster(t, dir, fmt.Sprintf(`{"proto":1,"workers":{
	  "aaaaaaaa": {"sessionId": %q, "pid": 200},
	  "bbbbbbbb": {"sessionId": %q, "pid": 100}}}`, sid, forkID))
	if SessionRunning(dir, sid).PID != 0 {
		t.Fatal("dead pid: not running")
	}
	writeRoster(t, dir, fmt.Sprintf(`{"workers":{%q: {"sessionId": %q, "pid": 100}}}`, sid.Key().String(), sid))
	if got := SessionRunning(dir, sid); got != (Live{PID: 100, Background: true}) {
		t.Fatalf("live worker for this id: running in the background, got %+v", got)
	}
	writeRoster(t, dir, fmt.Sprintf(`{"workers":{"aaaaaaaa": {"sessionId": %q, "pid": 0}}}`, sid))
	if SessionRunning(dir, sid).PID != 0 {
		t.Fatal("pid 0 is not a worker")
	}
}

func TestProcessAlive_RealPids(t *testing.T) {
	if !processAlive(os.Getpid()) {
		t.Error("own pid must be alive")
	}
	if processAlive(1<<22 - 1) {
		t.Error("absurd pid should not be alive")
	}
}

func writeLive(t *testing.T, dir string, pid int, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sessions", fmt.Sprintf("%d.json", pid)), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A terminal window started with `claude --resume <id>` is in sessions/, not
// in the roster: observed on 2.1.310, where the window's file carries the
// resumed id, not a fresh one.
func TestSessionRunning_TerminalSession(t *testing.T) {
	oldAlive, oldStart := processAlive, procStart
	defer func() { processAlive, procStart = oldAlive, oldStart }()
	processAlive = func(pid int) bool { return pid == 100 || pid == 300 }
	procStart = func(pid int) string { return map[int]string{100: "95310080", 300: "777"}[pid] }

	dir := t.TempDir()
	writeLive(t, dir, 1, "{not json")
	if err := os.Mkdir(filepath.Join(dir, "sessions", "2.json"), 0o755); err != nil { // unreadable as a file
		t.Fatal(err)
	}
	writeLive(t, dir, 200, fmt.Sprintf(`{"pid":200,"sessionId":%q,"procStart":"1","kind":"interactive"}`, sid))
	writeLive(t, dir, 300, `{"pid":300,"sessionId":"other","procStart":"777"}`)
	if got := SessionRunning(dir, sid); got.PID != 0 {
		t.Fatalf("dead pid, other id, bad json: not running, got %+v", got)
	}
	writeLive(t, dir, 100, fmt.Sprintf(`{"pid":100,"sessionId":%q,"procStart":"95310080","kind":"interactive"}`, sid))
	if got := SessionRunning(dir, sid); got != (Live{PID: 100}) {
		t.Fatalf("live terminal session: running, not in the background, got %+v", got)
	}
	writeLive(t, dir, 100, fmt.Sprintf(`{"pid":100,"sessionId":%q,"procStart":"4"}`, sid))
	if got := SessionRunning(dir, sid); got.PID != 0 {
		t.Fatalf("pid recycled since the file was written (start time differs): not running, got %+v", got)
	}
	writeLive(t, dir, 100, fmt.Sprintf(`{"pid":100,"sessionId":%q}`, sid))
	if got := SessionRunning(dir, sid); got.PID != 100 {
		t.Fatalf("no procStart recorded: the live pid is trusted, as Claude Code does, got %+v", got)
	}
	writeLive(t, dir, 0, fmt.Sprintf(`{"pid":0,"sessionId":%q}`, sid))
	if err := os.Remove(filepath.Join(dir, "sessions", "100.json")); err != nil {
		t.Fatal(err)
	}
	if got := SessionRunning(dir, sid); got.PID != 0 {
		t.Fatalf("pid 0 is not a session, got %+v", got)
	}
}

func TestSessionRunning_WorkerWinsOverItsTerminalEntry(t *testing.T) {
	old := processAlive
	defer func() { processAlive = old }()
	processAlive = func(int) bool { return true }
	dir := t.TempDir()
	writeRoster(t, dir, fmt.Sprintf(`{"workers":{%q: {"sessionId": %q, "pid": 100}}}`, sid.Key().String(), sid))
	writeLive(t, dir, 100, fmt.Sprintf(`{"pid":100,"sessionId":%q}`, sid))
	if got := SessionRunning(dir, sid); got != (Live{PID: 100, Background: true}) {
		t.Fatalf("a worker is attached to, got %+v", got)
	}
}

func TestReadProcStart(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "7"), 0o755); err != nil {
		t.Fatal(err)
	}
	// comm with a space and a ')' must not shift the fields.
	stat := "7 (a b) c) S 1 7 7 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 96939642 1000 50"
	if err := os.WriteFile(filepath.Join(root, "7", "stat"), []byte(stat), 0o600); err != nil {
		t.Fatal(err)
	}
	noPS := func(int) (string, error) { t.Fatal("ps must not run when /proc has the pid"); return "", nil }
	if got := readProcStart(root, 7, noPS); got != "96939642" {
		t.Errorf("proc: got %q", got)
	}
	if err := os.WriteFile(filepath.Join(root, "7", "stat"), []byte("7 (x) S 1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readProcStart(root, 7, noPS); got != "" {
		t.Errorf("short stat: got %q", got)
	}
	ps := func(pid int) (string, error) { return "Wed Oct 29 08:01:02 2026\n", nil }
	if got := readProcStart(root, 8, ps); got != "Wed Oct 29 08:01:02 2026" {
		t.Errorf("ps fallback: got %q", got)
	}
	failing := func(int) (string, error) { return "", fmt.Errorf("exit status 1") }
	if got := readProcStart(root, 8, failing); got != "" {
		t.Errorf("ps failure: got %q", got)
	}
}

func TestProcStart_RealPid(t *testing.T) {
	if procStart(os.Getpid()) == "" {
		t.Error("own start time must be readable")
	}
	if out, err := psLstart(os.Getpid()); err != nil || strings.TrimSpace(out) == "" {
		t.Errorf("ps lstart: %q %v", out, err)
	}
}

func TestLockSession(t *testing.T) {
	dir := t.TempDir()
	unlock, err := lockSession(dir, sid.String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockSession(dir, sid.String()); !errors.Is(err, errLocked) {
		t.Fatalf("second lock while held: want errLocked, got %v", err)
	}
	other, err := lockSession(dir, "other")
	if err != nil {
		t.Fatalf("another PR's lock is independent: %v", err)
	}
	other()
	unlock()
	again, err := lockSession(dir, sid.String())
	if err != nil {
		t.Fatalf("after unlock: %v", err)
	}
	again()
	if _, err := lockSession(filepath.Join(dir, "missing"), sid.String()); err == nil || errors.Is(err, errLocked) {
		t.Errorf("unopenable lock file: want a plain error, got %v", err)
	}
}

// For one release a PR's lock is two files, the cache directory's of the
// build before and the one beside the ledger, so either build's click
// excludes the other's tick.
func TestOSLockTakesTheCacheAndTheStateLock(t *testing.T) {
	h := osHost{cacheBase: t.TempDir(), stateDir: t.TempDir()}
	unlock, err := h.lock(sid.String())
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(h.cacheBase, "claude-review")
	beside := filepath.Join(h.stateDir, "claude-review", "locks")
	if fi, err := os.Stat(beside); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("the lock directory beside the ledger: %v %v", fi, err)
	}
	for _, dir := range []string{old, beside} {
		if _, err := lockSession(dir, sid.String()); !errors.Is(err, errLocked) {
			t.Errorf("%s: want its lock file held, got %v", dir, err)
		}
	}
	if _, err := h.lock(sid.String()); !errors.Is(err, errLocked) {
		t.Fatalf("second lock while held: want errLocked, got %v", err)
	}
	unlock()
	for _, dir := range []string{old, beside} {
		again, err := lockSession(dir, sid.String())
		if err != nil {
			t.Errorf("%s: after unlock: %v", dir, err)
			continue
		}
		again()
	}
}

// A build before this one holding only the cache lock, or a later one
// holding only the state lock, keeps this one out, and a failed second
// lock gives the first back.
func TestOSLockYieldsToEitherFile(t *testing.T) {
	h := osHost{cacheBase: t.TempDir(), stateDir: t.TempDir()}
	beside, err := lockDir(h.stateDir)
	if err != nil {
		t.Fatal(err)
	}
	old, err := cacheDir(h.cacheBase)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{old, beside} {
		other, err := lockSession(dir, sid.String())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.lock(sid.String()); !errors.Is(err, errLocked) {
			t.Errorf("%s held elsewhere: want errLocked, got %v", dir, err)
		}
		other()
	}
	unlock, err := h.lock(sid.String())
	if err != nil {
		t.Fatalf("a failed lock kept a file: %v", err)
	}
	unlock()
	if _, err := (osHost{cacheBase: "relative", stateDir: h.stateDir}).lock(sid.String()); err == nil {
		t.Error("no usable cache dir: want an error")
	}
	if _, err := (osHost{cacheBase: h.cacheBase, stateDir: "relative"}).lock(sid.String()); err == nil {
		t.Error("no usable state dir: want an error")
	}
}

func writeJob(t *testing.T, dir, state string) {
	t.Helper()
	d := filepath.Join(dir, "jobs", sid.Key().String())
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "state.json"), []byte(`{"state":"`+state+`","tempo":"idle"}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A background worker stays alive and idle after its round ends (seen for
// 25 minutes on 2.1.314), so a live worker alone does not mean a round runs.
func TestRoundRunning(t *testing.T) {
	dir := t.TempDir()
	old := processAlive
	defer func() { processAlive = old }()
	processAlive = func(pid int) bool { return pid == 100 }
	writeRoster(t, dir, fmt.Sprintf(`{"workers":{%q: {"sessionId": %q, "pid": 100}}}`, sid.Key().String(), sid))

	if !RoundRunning(dir, sid) {
		t.Error("a live worker with no job state must count as running")
	}
	for state, want := range map[string]bool{"working": true, "done": false, "blocked": false, "stopped": false} {
		writeJob(t, dir, state)
		if JobState(dir, sid) != state {
			t.Errorf("job state %q read as %q", state, JobState(dir, sid))
		}
		if got := RoundRunning(dir, sid); got != want {
			t.Errorf("live worker, job %s: running %v", state, got)
		}
	}
	// Unknown means hands off: a state this tool has never seen, or a
	// roster it cannot read, is a round that may still be going.
	writeJob(t, dir, "something new")
	if !RoundRunning(dir, sid) {
		t.Error("an unknown job state read as a finished round")
	}
	writeRoster(t, dir, "{not json")
	writeJob(t, dir, "done")
	if !RoundRunning(dir, sid) {
		t.Error("an unreadable roster read as no round running")
	}
	writeRoster(t, dir, `{"workers":{}}`)
	writeJob(t, dir, "working")
	if RoundRunning(dir, sid) {
		t.Error("a job left at working with no live worker is not running")
	}
}

// A blocked job says why in its own words: needs when it asks the user
// something, detail otherwise (a permission it lacks). Observed on 2.1.314.
func TestBlockedOn(t *testing.T) {
	dir := t.TempDir()
	d := filepath.Join(dir, "jobs", sid.Key().String())
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	for body, want := range map[string]string{
		`{"state":"blocked","detail":"review held","needs":"Does the log say X?"}`: "Does the log say X?",
		`{"state":"blocked","detail":"stalled: needs Bash permission"}`:            "stalled: needs Bash permission",
		`{"state":"blocked"}`: "",
	} {
		if err := os.WriteFile(filepath.Join(d, "state.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if why, ok := BlockedOn(dir, sid); !ok || why != want {
			t.Errorf("%s: got %q %v, want %q", body, why, ok, want)
		}
	}
	writeJob(t, dir, "working")
	if why, ok := BlockedOn(dir, sid); ok {
		t.Errorf("a working job read as blocked on %q", why)
	}
}

// Seen 2026-11-20 on 2.1.325: a worker that had posted its review moved to
// a bg-spare process the roster no longer listed, and its job stayed at
// working, tempo idle, with no update since. Tick read that as a window
// and the round as running for good, so the PR showed running for 20
// minutes after the review was posted.
func TestRoundRunningIdleBackgroundOutsideTheRoster(t *testing.T) {
	dir := t.TempDir()
	oldAlive, oldNow := processAlive, jobNow
	defer func() { processAlive, jobNow = oldAlive, oldNow }()
	processAlive = func(pid int) bool { return pid == 100 }
	writeRoster(t, dir, `{"workers":{}}`)
	if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sessions", "100.json"), []byte(fmt.Sprintf(`{"pid":100,"sessionId":%q,"kind":"bg"}`, sid)), 0o600); err != nil {
		t.Fatal(err)
	}
	d := filepath.Join(dir, "jobs", sid.Key().String())
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "state.json"), []byte(`{"state":"working","tempo":"idle","updatedAt":"2026-11-20T13:16:31.185Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	jobNow = func() time.Time { return time.Date(2026, 11, 20, 13, 20, 0, 0, time.UTC) }
	if !RoundRunning(dir, sid) {
		t.Error("idle for 4 minutes: may be between steps, must count as running")
	}
	jobNow = func() time.Time { return time.Date(2026, 11, 20, 13, 30, 0, 0, time.UTC) }
	if RoundRunning(dir, sid) {
		t.Error("an unlisted bg session idle at working for 14 minutes read as running")
	}
	if err := os.WriteFile(filepath.Join(d, "state.json"), []byte(`{"state":"working","tempo":"active","updatedAt":"2026-11-20T13:16:31.185Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !RoundRunning(dir, sid) {
		t.Error("a job not idle must count as running however old")
	}
	if err := os.WriteFile(filepath.Join(dir, "sessions", "100.json"), []byte(fmt.Sprintf(`{"pid":100,"sessionId":%q}`, sid)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "state.json"), []byte(`{"state":"done"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !RoundRunning(dir, sid) {
		t.Error("a window on the session must count as running whatever its old job says")
	}
}

// A job idle at working for exactly idleEnded is stale.
func TestAJobIdleExactlyIdleEndedIsStale(t *testing.T) {
	old := jobNow
	defer func() { jobNow = old }()
	at := time.Date(2026, 11, 20, 13, 0, 0, 0, time.UTC)
	jobNow = func() time.Time { return at.Add(idleEnded) }
	if !(job{State: "working", Tempo: "idle", UpdatedAt: at}).stale() {
		t.Error("idle for exactly idleEnded read as not stale")
	}
}

// A session file named 0 that does not parse names no live process, so it
// is skipped rather than failing the scan.
func TestScanSessionsSkipsABrokenFileNamedZero(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sessions", "0.json"), []byte(`{`), 0o600); err != nil {
		t.Fatal(err)
	}
	if scan := scanSessions(dir); len(scan.failed) != 0 {
		t.Errorf("failed %+v", scan.failed)
	}
}

// Only a live session with a turn running is busy.
func TestScanSessionsBusy(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	alive, start := processAlive, procStart
	t.Cleanup(func() { processAlive, procStart = alive, start })
	processAlive = func(pid int) bool { return pid != 3 }
	procStart = func(int) string { return "" }
	id := func(n int) string { return fmt.Sprintf("%d1111111-1111-1111-1111-111111111111", n) }
	for n, status := range map[int]string{1: "busy", 2: "idle", 3: "busy"} {
		body := fmt.Sprintf(`{"pid":%d,"sessionId":%q,"status":%q}`, n, id(n), status)
		if err := os.WriteFile(filepath.Join(dir, "sessions", fmt.Sprintf("%d.json", n)), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := scanSessions(dir).busy()
	if len(got) != 1 || !got[mustSession(id(1))] {
		t.Errorf("busy %v, want only the live session with a turn running", got)
	}
}
