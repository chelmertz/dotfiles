package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestParseVerb(t *testing.T) {
	cases := map[string]string{
		"claude-review://acme/widgets/42/approve?at=" + sha + "&token=ab12": "approve",
		"claude-review://acme/widgets/42/attach":                            "attach",
		// Gone: no row has written either for days, and each is refused.
		"claude-review://acme/widgets/42/ignore":          "",
		"claude-review://acme/widgets/42/fork":            "",
		"claude-review://acme/widgets/42":                 "",
		"claude-review://acme/widgets/42/merge":           "",
		"claude-review://../widgets/42/ignore":            "",
		"https://github.com/acme/widgets/pull/42/approve": "",
	}
	for in, want := range cases {
		pr, verb, _, ok := ParseVerb(in)
		if verb != want || ok != (want != "") || (ok && pr != widgetsPR) {
			t.Errorf("%q: %+v %q %v", in, pr, verb, ok)
		}
	}
}

func verbHost(t *testing.T) *fakeHost {
	h := newHost(t, `{"terminal": false, "review_repos":["acme/*"]}`, true, true)
	h.d.Home = t.TempDir()
	h.d.StateDir = h.d.Home + "/.local/state" // the ledger stays in the test's dir
	return h
}

func TestApproveVerbNeedsAMintedToken(t *testing.T) {
	h := verbHost(t)
	l, err := OpenLedger(LedgerPath(h.d.StateDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.SetPRState(widgetsPR, PRState{State: stAwaiting, Kind: kindApprove, Head: sha, Since: t0}); err != nil {
		t.Fatal(err)
	}
	tok, err := l.MintToken(widgetsPR, sha)
	_ = l.Close()
	if err != nil {
		t.Fatal(err)
	}
	h.d.Gh = func(args ...string) (string, error) {
		h.ghCalls = append(h.ghCalls, args)
		if strings.Contains(strings.Join(args, " "), "-X POST") {
			return `{"html_url":"approved"}`, nil
		}
		return "open " + sha, nil // runApprove asks gh for the state and head alone
	}
	approvals := func() int {
		n := 0
		for _, c := range h.ghCalls {
			if slices.Contains(c, "event=APPROVE") {
				n++
			}
		}
		return n
	}

	if code := run([]string{"claude-review://acme/widgets/42/approve?at=" + sha + "&token=forged"}, h.d); code == 0 || approvals() != 0 {
		t.Fatalf("forged token: exit %d, approvals %d", code, approvals())
	}
	if code := run([]string{"claude-review://acme/widgets/42/approve?at=" + sha + "&token=" + tok.String()}, h.d); code != 0 || approvals() != 1 {
		t.Fatalf("minted token: exit %d, approvals %d: %s", code, approvals(), h.stderr)
	}
	if code := run([]string{"claude-review://acme/widgets/42/approve?at=" + sha + "&token=" + tok.String()}, h.d); code == 0 || approvals() != 1 {
		t.Errorf("reused token: exit %d, approvals %d", code, approvals())
	}
}

// attach never resumes a session itself: that would be a window under the
// user's own settings, which blocks rounds. A live worker is attached to;
// with none, Open Claude forks (TestOpenClaudeForksAnEndedReview).
func TestAttachVerbNeverResumes(t *testing.T) {
	h, fs := clickHost(t, true)
	if code := run([]string{"claude-review://acme/widgets/42/attach"}, h.d); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr)
	}
	if len(h.scripts) != 0 {
		t.Errorf("no worker, no review: scripts %q", h.scripts)
	}
	fs.workers = []Worker{workerFor(widgetsPR.RoundSessionID(), 500)}
	if code := run([]string{"claude-review://acme/widgets/42/attach"}, h.d); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr)
	}
	script := strings.Join(mapValues(h.scripts), "\n")
	if !strings.Contains(script, "attach'\\'' '\\''"+widgetsPR.RoundSessionID().Key().String()+"'\\''") || strings.Contains(script, "--resume") {
		t.Errorf("a live worker was not attached: %q", script)
	}
	h.locked = true
	if code := run([]string{"claude-review://acme/widgets/42/attach"}, h.d); code != 1 {
		t.Errorf("attach ignored the PR's lock: exit %d", code)
	}
}

func mapValues(m map[string]string) []string {
	var out []string
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// TestThunderbirdHostPassesNoVerbs pins the native host's pattern in
// nix/thunderbird.nix: mail must never carry an approve, attach or ignore
// link to the URL handler. Skipped where the nix file is not beside this
// module, as in the nix build's sandbox.
func TestThunderbirdHostPassesNoVerbs(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "nix", "thunderbird.nix"))
	if err != nil {
		t.Skip("nix/thunderbird.nix not beside this module")
	}
	m := regexp.MustCompile(`re\.fullmatch\(r"([^"]+)"`).FindSubmatch(b)
	if m == nil {
		t.Fatal("no re.fullmatch pattern in nix/thunderbird.nix")
	}
	full := regexp.MustCompile("^(?:" + string(m[1]) + ")$")
	for _, u := range []string{"claude-review://acme/widgets/42", "claude-review://acme/widgets/42?from=thunderbird"} {
		if !full.MatchString(u) {
			t.Errorf("pattern %s refuses %s", m[1], u)
		}
	}
	if u := "claude-review://acme/widgets/42?from=x&y=1"; full.MatchString(u) {
		t.Errorf("pattern %s passes %s", m[1], u)
	}
	for _, verb := range []string{"approve?at=" + sha + "&token=x", "attach", "fork", "ignore"} {
		if u := "claude-review://acme/widgets/42/" + verb; full.MatchString(u) {
			t.Errorf("pattern %s passes %s", m[1], u)
		}
	}
}

// A flag-shaped owner never names a PR, verb or not.
func TestParseVerbRefusesALeadingDash(t *testing.T) {
	for _, in := range []string{"claude-review://-u/x/1/attach", "claude-review://o/-t1/1/approve"} {
		if _, _, _, ok := ParseVerb(in); ok {
			t.Errorf("%q parsed", in)
		}
	}
}

// A verb the parser does not know is refused, never treated as attach.
func TestUnknownVerbIsRefused(t *testing.T) {
	h, fs := clickHost(t, true)
	fs.workers = []Worker{workerFor(widgetsPR.RoundSessionID(), 500)}
	if code := runVerb(h.d, Config{ReviewRepos: []string{"acme/widgets"}}, widgetsPR, "bogus", nil); code != 1 || len(h.scripts) != 0 {
		t.Fatalf("unknown verb: exit %d, scripts %q", code, h.scripts)
	}
	for _, v := range []string{"approve", "attach", "states"} {
		if _, got, _, ok := ParseVerb("claude-review://acme/widgets/42/" + v); !ok || got != v || !slices.Contains(knownVerbs, v) {
			t.Errorf("%s: parsed %q ok %v, known %v", v, got, ok, knownVerbs)
		}
	}
	for _, gone := range []string{"fork", "ignore"} {
		if code := run([]string{"claude-review://acme/widgets/42/" + gone}, h.d); code != 1 || len(h.scripts) != 0 {
			t.Errorf("the %s link: exit %d, scripts %q", gone, code, h.scripts)
		}
	}
}

// The Approve refusal says which: a window open, or one that cannot be read.
func TestApproveWindowRefusalNamesTheWindow(t *testing.T) {
	if err := approveWindowRefusal(widgetsPR, winOpen); !strings.Contains(err.Error(), "open in a window") {
		t.Errorf("open: %v", err)
	}
	if err := approveWindowRefusal(widgetsPR, winUnknown); strings.Contains(err.Error(), "open in a window") || !strings.Contains(err.Error(), windowUnknownNote) {
		t.Errorf("unknown: %v", err)
	}
}

// stats takes -days 1, and refuses 0.
func TestStatsDaysBound(t *testing.T) {
	h := verbHost(t)
	if code := run([]string{"stats", "-days", "1"}, h.d); code != 0 {
		t.Errorf("-days 1: exit %d: %s", code, h.stderr)
	}
	if code := run([]string{"stats", "-days", "0"}, h.d); code != 2 {
		t.Errorf("-days 0: exit %d", code)
	}
}

// An Approve click moves the PR as tick does on seeing the approval, so
// elly drops the spent Approve at once instead of showing it until elly's
// next poll and the tick after it.
func TestApproveVerbDropsTheRowAtOnce(t *testing.T) {
	h, fs := clickHost(t, true)
	ellyRecorder(t, h, fs)
	l, err := OpenLedger(LedgerPath(h.d.StateDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.SetPRState(widgetsPR, PRState{State: stAwaiting, Kind: kindApprove, Head: sha, Since: t0}); err != nil {
		t.Fatal(err)
	}
	if err := l.SetAnnotation(widgetsPR, Annotation{State: stateNeedsYou, Note: "LGTM"}); err != nil {
		t.Fatal(err)
	}
	tok, err := l.MintToken(widgetsPR, sha)
	_ = l.Close()
	if err != nil {
		t.Fatal(err)
	}
	h.d.Gh = func(args ...string) (string, error) {
		if strings.Contains(strings.Join(args, " "), "-X POST") {
			return `{"html_url":"approved"}`, nil
		}
		return "open " + sha, nil
	}
	if code := run([]string{"claude-review://acme/widgets/42/approve?at=" + sha + "&token=" + tok.String()}, h.d); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr)
	}
	l, err = OpenLedger(LedgerPath(h.d.StateDir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if s, _, err := l.PRState(widgetsPR); err != nil || s.State != stIdle {
		t.Errorf("state after the approve: %+v %v", s, err)
	}
	if !slices.Contains(fs.events, "DELETE") {
		t.Errorf("elly heard %q, want the row deleted: %s", fs.events, h.stderr)
	}
	if strings.Contains(h.stderr.String(), "row stays") {
		t.Errorf("a settled approval said it was not: %s", h.stderr)
	}
}
