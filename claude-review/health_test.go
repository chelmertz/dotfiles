package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHealthOf(t *testing.T) {
	timedOut := &ghCounter{calls: 2, timeouts: 2}
	refused := &ghCounter{calls: 5, auths: 1}
	cases := []struct {
		name   string
		err    error
		gh     *ghCounter
		status string
		note   string
	}{
		{"a clean pass", nil, &ghCounter{calls: 3}, healthOK, ""},
		{"keyring locked", errKeyringLocked, nil, healthAuth, noteHealthKeyring},
		{"one refused call in a pass that returned nil", nil, refused, healthAuth, noteHealthAuth},
		{"every call timed out", nil, timedOut, healthFailing, noteHealthTimeout},
		{"the first call timed out", fmt.Errorf("who am I on GitHub: %w", errGhTimeout), nil, healthFailing, noteHealthTimeout},
		{"breaker alone", breakerError(breakerDuplicate + "x"), nil, healthHeld, strings.TrimPrefix(Hold{kind: holdBreaker, cause: causeDuplicate}.note(), "paused: ")},
		{"breaker and a failed stop", errors.Join(errors.New("stop failed"), breakerError(breakerDuplicate+"x")), nil, healthFailing, noteHealthOther},
		{"Asked unreadable", errAskedUnreadable, nil, healthFailing, noteHealthAsked},
		{"review_repos empty", errNoReviewRepos, nil, healthFailing, noteHealthRepos},
		{"anything else", errors.New("disk full"), nil, healthFailing, noteHealthOther},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := healthOf(c.err, c.gh); got.Status != c.status || got.Note != c.note {
				t.Errorf("got %+v, want %s %q", got, c.status, c.note)
			}
		})
	}
}

func TestGhAuthRefused(t *testing.T) {
	for _, c := range []struct {
		err  string
		want bool
	}{
		{"exit status 1: HTTP 401: Bad credentials (https://api.github.com/graphql)", true},
		{"exit status 1: HTTP 403: Resource protected by organization SAML enforcement.", true},
		{"exit status 1: HTTP 403: API rate limit exceeded", false},
		{"exit status 1: HTTP 404: Not Found", false},
	} {
		if got := ghAuthRefused(errors.New(c.err)); got != c.want {
			t.Errorf("%q: %v", c.err, got)
		}
	}
	c := &ghCounter{gh: func(...string) (string, error) { return "", errors.New("HTTP 401: Bad credentials") }}
	_, _ = c.run("api", "user")
	if c.auths != 1 {
		t.Errorf("ghCounter counted %d refused logins", c.auths)
	}
}

// elly refuses an expiry past its cap, so every expiry sent must stay
// under it, the longest gap between ticks (a weekend night) included.
func TestHealthExpiryUnderEllysCap(t *testing.T) {
	if ellyMaxHealthTTL != 3*time.Hour {
		t.Errorf("ellyMaxHealthTTL is %v; elly's TestMaxHealthTTLLiteral pins 3h", ellyMaxHealthTTL)
	}
	start := time.Date(2026, 12, 4, 0, 0, 0, 0, time.Local)
	for m := 0; m < 7*24*60; m += 7 {
		now := start.Add(time.Duration(m) * time.Minute)
		if ttl := rowTTL(now); ttl >= ellyMaxHealthTTL || ttl < time.Minute {
			t.Fatalf("rowTTL at %s is %v", now, ttl)
		}
	}
}

// probeDeps answers loginctl with state and busctl with locked.
func probeDeps(state, locked string, err error) Deps {
	return Deps{Probe: func(argv []string) (string, error) {
		if err != nil {
			return "", err
		}
		switch argv[0] {
		case "loginctl":
			return state + "\n", nil
		case "busctl":
			if !strings.Contains(strings.Join(argv, " "), "--auto-start=no") {
				return "", errors.New("a probe that may start a keyring daemon")
			}
			return locked + "\n", nil
		}
		return "", errors.New("unexpected probe")
	}}
}

func TestLoggedOutAndKeyringLocked(t *testing.T) {
	for state, want := range map[string]bool{"closing": true, "offline": true, "lingering": false, "online": false, "active": false, "": false} {
		if got := loggedOut(probeDeps(state, "", nil)); got != want {
			t.Errorf("logind %q: logged out %v", state, got)
		}
	}
	if loggedOut(probeDeps("", "", errors.New("no loginctl"))) || loggedOut(Deps{}) {
		t.Error("an unanswered probe reads as logged out")
	}
	if !keyringLocked(probeDeps("", "b true", nil)) || keyringLocked(probeDeps("", "b false", nil)) || keyringLocked(probeDeps("", "", errors.New("no owner"))) {
		t.Error("keyring probe")
	}
}

// fakeEllyHealth is an elly that records health reports; the token file
// sits where reportHealth reads it.
func fakeEllyHealth(t *testing.T) (*Deps, *[]string, string) {
	t.Helper()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(b))
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	rt := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rt, "elly"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ellyTokenFile(rt), []byte("tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := &Deps{RuntimeDir: rt, Now: func() time.Time { return t0 }, Stderr: io.Discard}
	return d, &got, srv.URL
}

func TestSessionCheck(t *testing.T) {
	for _, c := range []struct {
		state  string
		cfgErr error
		code   int
		report bool
	}{
		{"closing", nil, 1, true},
		{"offline", nil, 1, true},
		{"closing", errors.New("bad config"), 1, false},
		{"active", nil, 0, false},
		{"lingering", nil, 0, false},
	} {
		d, got, url := fakeEllyHealth(t)
		d.Probe = probeDeps(c.state, "", nil).Probe
		cfg := Config{EllyURL: url}
		if code := sessionCheck(*d, cfg, c.cfgErr); code != c.code {
			t.Errorf("%s: exit %d, want %d", c.state, code, c.code)
		}
		if sent := len(*got) == 1 && strings.Contains((*got)[0], `"status":"paused"`); sent != c.report {
			t.Errorf("%s: reports %q", c.state, *got)
		}
	}
	// elly down: still a skip, so a logged-out tick never fails the unit.
	d, _, _ := fakeEllyHealth(t)
	d.Probe = probeDeps("closing", "", nil).Probe
	if code := sessionCheck(*d, Config{EllyURL: "http://127.0.0.1:1"}, nil); code != 1 {
		t.Errorf("elly down: exit %d", code)
	}
}

// No note ever carries an error's text: a token planted in each error
// class never reaches the body sent to elly. Shown failing against a note
// built from err.Error().
func TestHealthReportNeverCarriesErrorText(t *testing.T) {
	const planted = "ghp_PLANTEDtoken0123456789abcdefABCDEF"
	errs := []error{
		fmt.Errorf("gh api user: %w: HTTP 401 %s", errGhTimeout, planted),
		fmt.Errorf("%s: %w", planted, errKeyringLocked),
		errors.Join(errors.New(planted), breakerError(breakerDuplicate+planted)),
		breakerError(breakerDuplicate + planted),
		fmt.Errorf("%s: %w", planted, errAskedUnreadable),
		errors.New("exit status 1: " + planted),
	}
	for _, e := range errs {
		d, got, url := fakeEllyHealth(t)
		reportHealth(*d, Config{EllyURL: url}, healthOf(e, &ghCounter{calls: 1, auths: 1}))
		reportHealth(*d, Config{EllyURL: url}, healthOf(e, nil))
		if len(*got) != 2 {
			t.Fatalf("sent %d reports", len(*got))
		}
		for _, b := range *got {
			if strings.Contains(b, planted) || strings.Contains(b, "PLANTED") {
				t.Errorf("a report carried error text: %s", b)
			}
		}
	}
}

// Only a real tick past the lock reports: a dry run, --reset and a run
// that finds the lock held send nothing, so none of them can clear a banner
// a real failure put up. A real one does.
func TestOnlyARealTickReports(t *testing.T) {
	tick := func(cfg string, locked bool, args ...string) []string {
		t.Helper()
		d, got, url := fakeEllyHealth(t)
		h := newHost(t, strings.ReplaceAll(cfg, "ELLY", url), true, true)
		h.d.RuntimeDir, h.d.Now = d.RuntimeDir, d.Now
		h.d.Home = t.TempDir()
		h.d.StateDir = h.d.Home + "/.local/state"
		h.locked = locked
		_ = run(append([]string{"tick"}, args...), h.d)
		return *got
	}
	for _, args := range [][]string{{"--dry-run"}, {"--reset"}} {
		if got := tick(`{"elly_url":"ELLY"}`, false, args...); len(got) != 0 {
			t.Errorf("%v reported: %q", args, got)
		}
	}
	if got := tick(`{"review_repos":["acme/*"],"elly_url":"ELLY"}`, true); len(got) != 0 {
		t.Errorf("a tick that found the lock held reported: %q", got)
	}
	got := tick(`{"elly_url":"ELLY"}`, false)
	if len(got) != 1 || !strings.Contains(got[0], "PUT /api/v0/sources/claude-review/health") || !strings.Contains(got[0], `"status":"failing"`) || !strings.Contains(got[0], noteHealthRepos) {
		t.Errorf("a real tick reported %q", got)
	}
}

// The tick unit skips a logged-out run through the session check, runs
// once at every login (the target is reached again even when the user
// manager outlived the logout), and elly takes its reports. Asserted
// against nix/home.nix's literals; skipped where the file is not beside
// this module, as in the nix build's sandbox.
func TestTheNixUnitsWireHealth(t *testing.T) {
	b, err := os.ReadFile("../nix/home.nix")
	if err != nil {
		t.Skip("nix/home.nix not beside this module")
	}
	for _, want := range []string{
		`ExecCondition = "${lib.getExe claudeReview} tick --session-check";`,
		`Install.WantedBy = [ "graphical-session.target" ];`,
		`-health-sources=claude-review`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("nix/home.nix lacks %s", want)
		}
	}
}

// A report is dated by the tick's clock, and one elly takes leaves the
// journal alone.
func TestReportHealthUsesTheTicksClockAndSaysNothingOnSuccess(t *testing.T) {
	d, got, url := fakeEllyHealth(t)
	var stderr strings.Builder
	d.Stderr = &stderr
	reportHealth(*d, Config{EllyURL: url}, tickHealth{Status: "ok"})
	want := `"nextTickAt":"` + nextTick(t0).UTC().Format(time.RFC3339) + `"`
	if len(*got) != 1 || !strings.Contains((*got)[0], want) {
		t.Errorf("sent %q, want %s", *got, want)
	}
	if stderr.Len() != 0 {
		t.Errorf("a taken report was said: %q", stderr.String())
	}
}
