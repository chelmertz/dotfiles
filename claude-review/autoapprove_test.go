package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseAutoApprove(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	rules, err := parseAutoApprove([]string{"acme/widgets alice,Bob until=2026-12-20", "acme/gears carol"}, loc)
	if err != nil {
		t.Fatal(err)
	}
	want := []AutoApproveRule{
		{Repo: "acme/widgets", Authors: []string{"alice", "Bob"}, Until: time.Date(2026, 12, 21, 0, 0, 0, 0, loc)},
		{Repo: "acme/gears", Authors: []string{"carol"}},
	}
	if len(rules) != 2 || rules[0].Repo != want[0].Repo || !slices.Equal(rules[0].Authors, want[0].Authors) || !rules[0].Until.Equal(want[0].Until) ||
		rules[1].Repo != want[1].Repo || !rules[1].Until.IsZero() {
		t.Fatalf("got %+v", rules)
	}
	for _, bad := range []string{
		"acme/* alice",                     // a wildcard approves repos nobody named
		"acme/widgets",                     // no author: every author
		"acme/widgets alice until=20-12",   // an until nobody can read
		"acme/widgets alice when=tomorrow", // an unknown field
		"widgets alice",
		"acme/widgets alice,",
	} {
		if _, err := parseAutoApprove([]string{bad}, loc); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// until is inclusive in local time: the whole last day approves, the next
// day's first tick does not.
func TestAutoApproveRuleMatchesThroughItsLastDay(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	rules, err := parseAutoApprove([]string{"acme/widgets alice until=2026-12-20"}, loc)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		owner, repo, author string
		at                  time.Time
		want                bool
	}{
		{"acme", "widgets", "alice", time.Date(2026, 12, 20, 23, 59, 0, 0, loc), true},
		{"ACME", "Widgets", "Alice", time.Date(2026, 12, 9, 9, 0, 0, 0, loc), true},
		{"acme", "widgets", "alice", time.Date(2026, 12, 21, 0, 0, 0, 0, loc), false},
		{"acme", "widgets", "mallory", time.Date(2026, 12, 9, 9, 0, 0, 0, loc), false},
		{"acme", "gears", "alice", time.Date(2026, 12, 9, 9, 0, 0, 0, loc), false},
	}
	for _, c := range cases {
		if got := autoApproves(rules, c.owner, c.repo, c.author, c.at); got != c.want {
			t.Errorf("%s/%s by %s at %s: %v, want %v", c.owner, c.repo, c.author, c.at, got, c.want)
		}
	}
}

func TestLoadConfigReadsTheAutoApproveFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auto-approve"), []byte("# who\nacme/widgets alice\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path, dir)
	if err != nil || len(cfg.AutoApprove) != 1 || cfg.AutoApprove[0].Repo != "acme/widgets" {
		t.Fatalf("%+v %v", cfg.AutoApprove, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auto-approve"), []byte("acme/* alice\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path, dir); err == nil {
		t.Error("a bad rule loaded; it must fail the tick, never approve more")
	}
}

// A PR a rule matches gets its first round as if the user were asked on
// it; once a round has run, only pushes and replies start more, as after
// a real request GitHub clears.
func TestAutoApprovePRsCountAsAskedUntilTheirFirstRound(t *testing.T) {
	l := openTestLedger(t)
	rules := []AutoApproveRule{{Repo: "acme/widgets", Authors: []string{"alice"}}}
	notAsked := askedNotAsked
	pr := func(author string) EllyPR {
		a := notAsked
		return EllyPR{Url: widgetsPR.URL(), RepoOwner: "acme", RepoName: "widgets", Author: author, Asked: &a}
	}
	out, err := withAutoAsked([]EllyPR{pr("alice"), pr("mallory")}, rules, l, t0)
	if err != nil {
		t.Fatal(err)
	}
	if !out[0].requested() || out[1].requested() {
		t.Fatalf("alice %v, mallory %v", out[0].requested(), out[1].requested())
	}
	if _, err := l.db.Exec(`insert into rounds (pr, head, trigger, started_at) values (?, ?, 'test', ?)`, widgetsPR.URL(), sha, t0.Unix()); err != nil {
		t.Fatal(err)
	}
	out, err = withAutoAsked([]EllyPR{pr("alice")}, rules, l, t0)
	if err != nil || out[0].requested() {
		t.Fatalf("after a round: requested %v, %v", out[0].requested(), err)
	}
}

// autoHost is a PR offering Approve at sha with a live token, its rule,
// and a GitHub that answers with author, labels and commit authors.
func autoHost(t *testing.T, labels string, commitAuthors ...string) (*fakeHost, Config, func() int) {
	t.Helper()
	h := verbHost(t)
	l, err := OpenLedger(LedgerPath(h.d.StateDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.SetPRState(widgetsPR, PRState{State: stAwaiting, Kind: kindApprove, Head: sha, Since: t0}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.MintToken(widgetsPR, sha); err != nil {
		t.Fatal(err)
	}
	_ = l.Close()
	h.d.Gh = func(args ...string) (string, error) {
		h.ghCalls = append(h.ghCalls, args)
		line := strings.Join(args, " ")
		switch {
		case strings.Contains(line, "-X POST"):
			return `{"html_url":"approved"}`, nil
		case strings.Contains(line, "/commits"):
			return strings.Join(commitAuthors, "\n") + "\n", nil
		case strings.Contains(line, "auto-approve-facts"):
			return "alice\t" + sha + "\topen\t" + labels + "\n", nil
		}
		return "open " + sha, nil
	}
	cfg := Config{EllyURL: "http://127.0.0.1:1", AutoApprove: []AutoApproveRule{{Repo: "acme/widgets", Authors: []string{"alice"}}}}
	approvals := func() int {
		n := 0
		for _, c := range h.ghCalls {
			if slices.Contains(c, "event=APPROVE") {
				n++
			}
		}
		return n
	}
	return h, cfg, approvals
}

func TestAutoApproveApprovesACleanRoundWithADisclosure(t *testing.T) {
	h, cfg, approvals := autoHost(t, "", "alice", "alice")
	autoApprove(h.d, cfg, t0)
	if approvals() != 1 {
		t.Fatalf("approvals %d: %s", approvals(), h.stderr)
	}
	var body string
	for _, c := range h.ghCalls {
		if slices.Contains(c, "event=APPROVE") {
			for _, a := range c {
				if strings.HasPrefix(a, "body=") {
					body = a
				}
			}
		}
	}
	if !strings.Contains(body, "No human has read") || !strings.HasSuffix(body, "\n--claude") || !strings.Contains(body, sha[:9]) {
		t.Errorf("approval body %q", body)
	}
	l, err := OpenLedger(LedgerPath(h.d.StateDir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	var origin string
	if err := l.db.QueryRow(`select origin from decisions where facts_kind = 'approve'`).Scan(&origin); err != nil || origin != originTick {
		t.Errorf("logged origin %q, %v; want %q so the log tells it from a click", origin, err, originTick)
	}
	autoApprove(h.d, cfg, t0)
	if approvals() != 1 {
		t.Errorf("the spent token approved again: %d", approvals())
	}
}

func TestAutoApproveHoldsBack(t *testing.T) {
	ghFails := func(what string) func(string) (string, error) {
		return func(line string) (string, error) {
			if strings.Contains(line, what) {
				return "", errors.New("HTTP 502")
			}
			return "", errPassThrough
		}
	}
	facts := func(f string) func(string) (string, error) {
		return func(line string) (string, error) {
			if strings.Contains(line, "auto-approve-facts") {
				return f + "\n", nil
			}
			return "", errPassThrough
		}
	}
	cases := map[string]struct {
		labels  string
		authors []string
		cfg     func(*Config)
		gh      func(line string) (string, error)
		say     string // the reason the journal hears, once; "" for none
	}{
		"a no-auto-approve label":     {labels: "infra,no-auto-approve", authors: []string{"alice"}, say: "labelled no-auto-approve"},
		"a commit by someone else":    {authors: []string{"alice", "mallory"}, say: "a commit by mallory"},
		"a commit GitHub cannot name": {authors: []string{"alice", ""}, say: "a commit GitHub links to no account"},
		"no rule for the repo":        {authors: []string{"alice"}, cfg: func(c *Config) { c.AutoApprove[0].Repo = "acme/gears" }},
		"a rule past its until":       {authors: []string{"alice"}, cfg: func(c *Config) { c.AutoApprove[0].Until = t0 }},
		"a closed PR":                 {authors: []string{"alice"}, gh: facts("alice\t" + sha + "\tclosed\t"), say: "the PR is closed"},
		"a moved head":                {authors: []string{"alice"}, gh: facts("alice\tfeedface\topen\t"), say: "the head moved to feedface"},
		"an author no rule covers":    {authors: []string{"alice"}, gh: facts("mallory\t" + sha + "\topen\t"), say: "no rule covers its author mallory"},
		"unreadable facts":            {authors: []string{"alice"}, gh: facts("alice"), say: `unreadable PR facts "alice\n"`},
		"the PR unreadable":           {authors: []string{"alice"}, gh: ghFails("auto-approve-facts"), say: "reading the PR: HTTP 502"},
		"its commits unreadable":      {authors: []string{"alice"}, gh: ghFails("/commits"), say: "reading its commits: HTTP 502"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h, cfg, approvals := autoHost(t, c.labels, c.authors...)
			if c.cfg != nil {
				c.cfg(&cfg)
			}
			if c.gh != nil {
				next := h.d.Gh
				h.d.Gh = func(args ...string) (string, error) {
					if out, err := c.gh(strings.Join(args, " ")); !errors.Is(err, errPassThrough) {
						return out, err
					}
					return next(args...)
				}
			}
			autoApprove(h.d, cfg, t0)
			autoApprove(h.d, cfg, t0)
			if approvals() != 0 {
				t.Errorf("approved: %s", h.stderr)
			}
			// Every tick reads it again; the journal hears the reason once,
			// and nothing else.
			said := 0
			if c.say != "" {
				said = 1
			}
			if n := strings.Count(h.stderr.String(), "claude-review auto-approve:"); n != said || said == 1 && !strings.Contains(h.stderr.String(), "stays the user's: "+c.say+"\n") {
				t.Errorf("%d lines over two ticks, want %d saying %q: %s", n, said, c.say, h.stderr)
			}
		})
	}
}

// errPassThrough: a test's GitHub override leaves the call to autoHost's.
var errPassThrough = errors.New("pass through")

// The click's gates hold for tick too: an open window or a pending
// dismissal leaves the Approve to the user.
func TestAutoApproveKeepsTheClicksGates(t *testing.T) {
	h, cfg, approvals := autoHost(t, "", "alice")
	l, err := OpenLedger(LedgerPath(h.d.StateDir))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.AddDismissal(widgetsPR, reviewID(7), t0); err != nil {
		t.Fatal(err)
	}
	_ = l.Close()
	autoApprove(h.d, cfg, t0)
	if approvals() != 0 {
		t.Errorf("approved beside a pending dismissal: %s", h.stderr)
	}
}
