package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTickWithoutReviewReposRunsNothing(t *testing.T) {
	h := newHost(t, `{}`, true, true)
	h.d.Home = t.TempDir()
	h.d.StateDir = h.d.Home + "/.local/state" // the ledger stays in the test's dir
	if code := run([]string{"tick"}, h.d); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr)
	}
	if !strings.Contains(h.stderr.String(), "review_repos is empty") || len(h.ghCalls) != 0 || len(h.outputs) != 0 {
		t.Errorf("stderr %q, gh %v, outputs %v", h.stderr, h.ghCalls, h.outputs)
	}
}

func TestTickSkipsWhenAnotherTickRuns(t *testing.T) {
	h := newHost(t, `{"review_repos":["acme/*"]}`, true, true)
	h.d.Home = t.TempDir()
	h.d.StateDir = h.d.Home + "/.local/state" // the ledger stays in the test's dir
	h.locked = true
	if code := run([]string{"tick"}, h.d); code != 0 || len(h.ghCalls) != 0 {
		t.Errorf("exit %d, gh %v", code, h.ghCalls)
	}
}

func TestClickRecordsAcceptanceOnlyForReviewRepos(t *testing.T) {
	for _, c := range []struct {
		cfg  string
		want bool
	}{{`{"terminal": false, "review_repos":["acme/*"]}`, true}, {`{"terminal": false, "review_repos":["globex/*"]}`, false}} {
		h := newHost(t, c.cfg, true, true)
		h.d.Home = t.TempDir()
		h.d.StateDir = h.d.Home + "/.local/state" // the ledger stays in the test's dir
		h.d.Gh = func(args ...string) (string, error) {
			h.ghCalls = append(h.ghCalls, args)
			return `{"state":"open","head":{"sha":"h7"},"base":{"ref":"main"}}`, nil
		}
		if code := run([]string{target}, h.d); code != 0 {
			t.Fatalf("click exit %d: %s", code, h.stderr)
		}
		l, err := OpenLedger(LedgerPath(h.d.StateDir))
		if err != nil {
			t.Fatal(err)
		}
		a, ok, _ := l.Acceptance(widgetsPR)
		_ = l.Close()
		if ok != c.want || (ok && (a.Head != "h7" || a.Base != "main")) {
			t.Errorf("%s: accepted=%v %+v", c.cfg, ok, a)
		}
	}
}

func TestRunTickAsksGitHubWhoTheUserIs(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	for _, c := range []struct {
		cfg    string
		ghErr  error
		want   int
		asksGh bool
	}{
		{`{"review_repos":["acme/*"],"elly_url":"` + down.URL + `"}`, nil, 1, true},
		{`{"review_repos":["acme/*"],"elly_url":"` + down.URL + `","github_user":"me"}`, nil, 1, false},
		{`{"review_repos":["acme/*"],"elly_url":"` + down.URL + `"}`, errors.New("401"), 1, true},
	} {
		h := newHost(t, c.cfg, true, true)
		h.d.Home = t.TempDir()
		h.d.StateDir = h.d.Home + "/.local/state" // the ledger stays in the test's dir
		asked := false
		h.d.Gh = func(args ...string) (string, error) {
			if strings.Join(args, " ") == "api user --jq .login" {
				asked = true
			}
			return "me\n", c.ghErr
		}
		if code := run([]string{"tick"}, h.d); code != c.want || asked != c.asksGh {
			t.Errorf("%s (gh err %v): exit %d, asked gh %v; stderr %q", c.cfg, c.ghErr, code, asked, h.stderr)
		}
		if c.ghErr == nil && !strings.Contains(h.stderr.String(), "elly") {
			t.Errorf("elly being down is not what failed: %q", h.stderr)
		}
	}
}

// `tick --self-check` runs the check by hand, whatever version the ledger
// holds; a failure trips the breaker like the timer's would.
func TestTickSelfCheckFlagRunsTheCheck(t *testing.T) {
	h, fs := clickHost(t, true)
	h.captured = []string{"rc noise\n2.1.315 (Claude Code)\n"}
	fs.unreadable = true
	if code := run([]string{"tick", "--self-check"}, h.d); code != 1 {
		t.Errorf("exit %d: %s", code, h.stderr)
	}
	reason, _ := h.ledger(t).Tripped()
	if !strings.Contains(reason, "the self-check on 2.1.315 (Claude Code) failed") || !strings.Contains(notified(h), "self-check") {
		t.Errorf("breaker %q, notified %q", reason, notified(h))
	}
	if len(h.ghCalls) != 0 {
		t.Errorf("a self-check asked GitHub: %q", h.ghCalls)
	}
}

// A click hands the PR over, and a PR the user was only asked about in a
// DM is invisible to elly until the user is a reviewer: the click requests
// the user's own review, unless the user wrote the PR, is already asked, or
// has reviewed it.
func TestClickRequestsTheUsersOwnReview(t *testing.T) {
	for _, c := range []struct {
		name, pull, reviews string
		want                bool
	}{
		{"asked in a DM only", `{"state":"open","user":{"login":"bob"},"requested_reviewers":[],"head":{"sha":"h7"},"base":{"ref":"main"}}`, `[]`, true},
		{"the user's own PR", `{"state":"open","user":{"login":"Me"},"requested_reviewers":[],"head":{"sha":"h7"},"base":{"ref":"main"}}`, `[]`, false},
		{"already asked", `{"state":"open","user":{"login":"bob"},"requested_reviewers":[{"login":"me"}],"head":{"sha":"h7"},"base":{"ref":"main"}}`, `[]`, false},
		{"already reviewed", `{"state":"open","user":{"login":"bob"},"requested_reviewers":[],"head":{"sha":"h7"},"base":{"ref":"main"}}`, `[{"user":{"login":"me"},"state":"APPROVED"}]`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHost(t, `{"terminal": false, "review_repos":["acme/*"], "github_user":"me"}`, true, true)
			h.d.Home = t.TempDir()
			h.d.StateDir = h.d.Home + "/.local/state" // the ledger stays in the test's dir
			var requested []string
			h.d.Gh = func(args ...string) (string, error) {
				h.ghCalls = append(h.ghCalls, args)
				joined := strings.Join(args, " ")
				switch {
				case strings.Contains(joined, "requested_reviewers"):
					requested = append(requested, joined)
					return `{}`, nil
				case strings.HasSuffix(joined, "pulls/42/reviews"):
					return c.reviews, nil
				}
				return c.pull, nil
			}
			if code := run([]string{target}, h.d); code != 0 {
				t.Fatalf("click exit %d: %s", code, h.stderr)
			}
			want := "api -X POST repos/acme/widgets/pulls/42/requested_reviewers -f reviewers[]=me"
			if got := len(requested) == 1 && requested[0] == want; got != c.want {
				t.Errorf("requested %q, want a request: %v", requested, c.want)
			}
			if strings.Contains(h.stderr.String(), "could not add you") {
				t.Errorf("a request that went through reported a failure: %q", h.stderr)
			}
		})
	}
}

// The machine's start fails a launch whose command failed, naming the last
// line it printed, and keeps a timeout matchable.
func TestNewTickHostStartFailures(t *testing.T) {
	h := verbHost(t)
	h.d.Output = func(string, []string) (string, error) { return "a\nno such flag\n", errors.New("exit 1") }
	th := newTickHost(h.d, Config{}, nil, "me")
	if err := th.start("/clone", []string{"claude"}); err == nil || !strings.Contains(err.Error(), "no such flag") {
		t.Errorf("failed: %v", err)
	}
	h.d.Output = func(string, []string) (string, error) { return "", errTimedOut }
	th = newTickHost(h.d, Config{}, nil, "me")
	if err := th.start("/clone", []string{"claude"}); !errors.Is(err, errTimedOut) {
		t.Errorf("timed out: %v", err)
	}
	h.d.Output = func(string, []string) (string, error) { return "", nil }
	th = newTickHost(h.d, Config{}, nil, "me")
	if err := th.start("/clone", []string{"claude"}); err != nil {
		t.Errorf("ok: %v", err)
	}
}

// tick --reset clears a tripped breaker.
func TestTickResetClearsTheBreaker(t *testing.T) {
	h := verbHost(t)
	if err := h.ledger(t).Trip(originTick, "too many"); err != nil {
		t.Fatal(err)
	}
	if code := runTick([]string{"--reset"}, h.d); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr)
	}
	if reason, _ := h.ledger(t).Tripped(); reason != "" {
		t.Errorf("still tripped: %q", reason)
	}
}

// A PR in review_repos whose repository has no local clone gets one at
// clone_path, so a review request on a new repo runs without the user. Any
// other repo, or a clone that fails, keeps the "not cloned" error.
func TestNewTickHostClonesAllowedRepos(t *testing.T) {
	cases := []struct {
		name     string
		pr       PR
		cloneErr error
		wantDir  string
		wantCall string
	}{
		{"allowed", PR{Owner: "acme", Repo: "widgets"}, nil, "/c/acme/widgets", "acme/widgets /c/acme/widgets"},
		{"not allowed", PR{Owner: "other", Repo: "widgets"}, nil, "", ""},
		{"clone fails", PR{Owner: "acme", Repo: "widgets"}, errors.New("denied"), "", "acme/widgets /c/acme/widgets"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := verbHost(t)
			cloned := false
			var calls []string
			h.d.FindRepo = func(_ []string, _ string, pr PR) (string, string, error) {
				if cloned {
					return "/c/" + pr.Owner + "/" + pr.Repo, "origin", nil
				}
				return "", "", &notFoundError{pr: pr, target: "/c/" + pr.Owner + "/" + pr.Repo}
			}
			h.d.Clone = func(slug, target string) error {
				calls = append(calls, slug+" "+target)
				cloned = c.cloneErr == nil
				return c.cloneErr
			}
			th := newTickHost(h.d, Config{ReviewRepos: []string{"acme/*"}}, nil, "me")
			dir, _, err := th.findRepo(c.pr)
			if dir != c.wantDir || (c.wantDir == "") != (err != nil) {
				t.Errorf("dir %q, err %v; want dir %q", dir, err, c.wantDir)
			}
			if got := strings.Join(calls, ";"); got != c.wantCall {
				t.Errorf("clone calls %q, want %q", got, c.wantCall)
			}
			if c.cloneErr != nil && (err == nil || !strings.Contains(err.Error(), "denied")) {
				t.Errorf("a failed clone hid its reason: %v", err)
			}
		})
	}
}

// --session-check beside another mode is a usage error, which exits 0
// without probing the session: the unit's ExecCondition reads a non-zero
// exit as a skip, and a usage error must not skip the tick.
func TestTickSessionCheckBesideAnotherModeExitsZero(t *testing.T) {
	for _, other := range []string{"--dry-run", "--reset", "--self-check"} {
		h := newHost(t, `{}`, true, true)
		h.d.Probe = probeDeps("closing", "", nil).Probe
		if code := runTick([]string{other, "--session-check"}, h.d); code != 0 {
			t.Errorf("%s --session-check: exit %d: %s", other, code, h.stderr)
		}
	}
}
