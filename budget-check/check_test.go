package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The embedded file is what the timer runs with; a typo in it must fail the
// build, not silently drop a budget.
func TestShippedBudgetsParse(t *testing.T) {
	bs, err := parseBudgets(defaultBudgets)
	if err != nil {
		t.Fatal(err)
	}
	if len(bs) < 10 {
		t.Fatalf("only %d budgets parsed", len(bs))
	}
}

func TestParseBudgetsRejectsWhatWouldSilentlyNotApply(t *testing.T) {
	for _, bad := range []string{
		"lines xsession",       // no limit
		"line xsession 10",     // unknown kind
		"cpu x 10",             // duration without unit
		"mem x lots",           // not a size
		"disk tmp-packs 1G",    // unknown disk key
		"lines a 1\nlines a 2", // duplicate
	} {
		if _, err := parseBudgets(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]float64{
		"400M": 400 << 20, "1G": 1 << 30, "168.2M": 168.2 * (1 << 20), "512K": 512 << 10, "900B": 900,
		"13.1GB": 13.1e9, "20.48kB": 20480, "0B": 0,
	} {
		if got, err := parseSize(in); err != nil || got != want {
			t.Errorf("%s = %v %v, want %v", in, got, err, want)
		}
	}
}

// Lines as `journalctl --output=json` prints them, including the shapes of
// "Consumed" systemd writes for short and long runs, a templated unit, and a
// binary message (an array of bytes, not a string).
const journal = `{"SYSLOG_IDENTIFIER":"ai9vmy2aqsvhkqkmqdqz954hhpzmddpa-p-launcher-links","MESSAGE":"skip m/a x (not open)"}
{"SYSLOG_IDENTIFIER":"ai9vmy2aqsvhkqkmqdqz954hhpzmddpa-p-launcher-links","MESSAGE":"skip m/b y (not open)"}
{"SYSLOG_IDENTIFIER":"/nix/store/g3ndj223nzn2y64c1jx4qcsjhn1swd20-gdm-50.3/libexec/gdm-x-session","MESSAGE":"hi"}
{"SYSLOG_IDENTIFIER":"systemd","MESSAGE":"git-freshen.service: Consumed 3min 8.926s CPU time over 3min 27.559s wall clock time, 5.8G memory peak."}
{"SYSLOG_IDENTIFIER":"systemd","MESSAGE":"git-freshen.service: Consumed 5.682s CPU time over 18.223s wall clock time, 81.5M memory peak."}
{"SYSLOG_IDENTIFIER":"systemd","MESSAGE":"git-freshen.service: Consumed 7.624s CPU time over 1min 2.437s wall clock time, 168.2M memory peak."}
{"SYSLOG_IDENTIFIER":"systemd","MESSAGE":"backup@vps.service: Consumed 188ms CPU time, 2.1M memory peak."}
{"SYSLOG_IDENTIFIER":"xsession","MESSAGE":[104,105]}
not json at all
`

func TestReadJournal(t *testing.T) {
	m := readJournal(strings.NewReader(journal))
	if m.lines["p-launcher-links"] != 2 || m.lines["gdm-x-session"] != 1 || m.lines["systemd"] != 4 || m.lines["xsession"] != 1 {
		t.Errorf("lines %v", m.lines)
	}
	g := m.runs["git-freshen"]
	if len(g) != 3 || g[0].cpu < 188.9 || g[0].cpu > 189 || g[1].mem != 81.5*(1<<20) {
		t.Errorf("git-freshen runs %+v", g)
	}
	if b := m.runs["backup"]; len(b) != 1 || b[0].cpu != 0.188 {
		t.Errorf("templated unit %+v", b)
	}
}

// Judged on the median run: the one 3-minute run from before a fix does not
// trip the budget the two runs after it keep. And the wildcard catches an
// identifier nobody thought to budget.
func TestEvaluate(t *testing.T) {
	m := readJournal(strings.NewReader(journal))
	m.disk = map[string]diskValue{"tmp-pack": {bytes: 2 << 30}, "docker-reclaimable": {err: "docker system df: Cannot connect"}}
	bs, err := parseBudgets("lines * 1\ncpu git-freshen 30s\nmem git-freshen 400M\ncpu absent 1s\ndisk tmp-pack 1G\ndisk docker-reclaimable 16G")
	if err != nil {
		t.Fatal(err)
	}
	over := map[string]bool{}
	for _, r := range evaluate(bs, m) {
		over[r.b.kind+" "+r.b.key] = r.over
	}
	want := map[string]bool{
		"cpu git-freshen": false, "mem git-freshen": false, "cpu absent": false,
		"disk tmp-pack": true, "disk docker-reclaimable": true, // unmeasurable is a failure
		"lines p-launcher-links": true, "lines systemd": true, // over the wildcard
	}
	for k, w := range want {
		if over[k] != w {
			t.Errorf("%s over=%v, want %v (all: %v)", k, over[k], w, over)
		}
	}
	if _, ok := over["lines xsession"]; ok {
		t.Error("an identifier within the wildcard budget got a row")
	}
}

func TestRunIsSilentWithinBudgetAndNotifiesOnceOver(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "b.txt")
	m := measurements{lines: map[string]int{"a": 5, "b": 50, "c": 60}, runs: map[string][]unitRun{}}
	fake := func([]budget, time.Duration) (measurements, error) { return m, nil }
	var notes []string
	note := func(s string) { notes = append(notes, s) }

	if err := os.WriteFile(file, []byte("lines * 100\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if code := run([]string{"--budgets", file}, &out, note, fake); code != 0 || out.Len() != 0 || len(notes) != 0 {
		t.Fatalf("within budget: exit %d, printed %q, notified %v", code, out.String(), notes)
	}
	if err := os.WriteFile(file, []byte("lines * 10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"--budgets", file}, &out, note, fake); code != 1 || len(notes) != 1 || strings.Count(notes[0], "\n") != 1 {
		t.Fatalf("two over: exit %d, notified %q", code, notes)
	}
	notes = nil
	out.Reset()
	if code := run([]string{"--budgets", file, "--report"}, &out, note, fake); code != 0 || len(notes) != 0 || !strings.Contains(out.String(), "OVER lines b") {
		t.Fatalf("--report: exit %d, notified %v, printed %q", code, notes, out.String())
	}
}

func TestTmpPackBytes(t *testing.T) {
	root := t.TempDir()
	pack := filepath.Join(root, "ns", "proj", "clone", ".git", "objects", "pack")
	if err := os.MkdirAll(pack, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, size := range map[string]int{"tmp_pack_x": 300, "tmp_idx_y": 20, "pack-abc.pack": 5000} {
		if err := os.WriteFile(filepath.Join(pack, name), make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := tmpPackBytes([]string{root}); got != 320 {
		t.Fatalf("got %d, want 320", got)
	}
}

func TestDockerReclaimable(t *testing.T) {
	out := `{"Reclaimable":"13.1GB (82%)","Type":"Images"}
{"Reclaimable":"20.48kB (83%)","Type":"Containers"}
{"Reclaimable":"0B","Type":"Build Cache"}`
	if got, err := dockerReclaimable(out); err != nil || got != 13100020480 {
		t.Fatalf("%d %v", got, err)
	}
	if _, err := dockerReclaimable(""); err == nil {
		t.Fatal("empty output measured as zero")
	}
}

func TestNormIdent(t *testing.T) {
	for in, want := range map[string]string{
		"ai9vmy2aqsvhkqkmqdqz954hhpzmddpa-p-launcher-links":                          "p-launcher-links",
		"/nix/store/7znnh339k6q32s9z04lf4md8gif5v3zw-gdm-50.3/libexec/gdm-x-session": "gdm-x-session",
		"xsession": "xsession", "": "?",
	} {
		if got := normIdent(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}
