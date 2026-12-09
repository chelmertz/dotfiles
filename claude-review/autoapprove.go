package main

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/chelmertz/dotfiles/claude-review/ids"
)

// AutoApproveRule lets tick approve, as a click on the row's Approve link
// would, a PR in Repo whose author and every commit author is one of
// Authors, until Until (the first instant it no longer matches; zero: no
// end). It exists for a stretch the user cannot click, and costs the
// guarantee that a human read the PR before the approval: see the README,
// "Approving automatically".
type AutoApproveRule struct {
	Repo    string
	Authors []string
	Until   time.Time
}

// noAutoApproveLabel on a PR leaves its Approve to the user. Anyone who
// can label the PR can stop the automation without the user's machine.
const noAutoApproveLabel = "no-auto-approve"

var ruleRepo = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// parseAutoApprove reads the auto-approve file's lines, one rule each:
// "owner/repo login[,login...] [until=YYYY-MM-DD]", until inclusive in loc.
// A line it cannot read fails the whole file: a typo must stop approvals,
// never widen them.
func parseAutoApprove(lines []string, loc *time.Location) ([]AutoApproveRule, error) {
	var rules []AutoApproveRule
	for _, line := range lines {
		f := strings.Fields(line)
		if len(f) < 2 || len(f) > 3 || !ruleRepo.MatchString(f[0]) {
			return nil, fmt.Errorf("claude-review: auto-approve: %q is not \"owner/repo login[,login] [until=YYYY-MM-DD]\"", line)
		}
		r := AutoApproveRule{Repo: f[0], Authors: strings.Split(f[1], ",")}
		if slices.Contains(r.Authors, "") {
			return nil, fmt.Errorf("claude-review: auto-approve: %q names an empty author", line)
		}
		if len(f) == 3 {
			day, ok := strings.CutPrefix(f[2], "until=")
			d, err := time.ParseInLocation(time.DateOnly, day, loc)
			if !ok || err != nil {
				return nil, fmt.Errorf("claude-review: auto-approve: %q: want until=YYYY-MM-DD", line)
			}
			r.Until = d.AddDate(0, 0, 1)
		}
		rules = append(rules, r)
	}
	return rules, nil
}

// autoApproves: a rule in force at now covers owner/repo by author.
func autoApproves(rules []AutoApproveRule, owner, repo, author string, now time.Time) bool {
	for _, r := range rules {
		if strings.EqualFold(r.Repo, owner+"/"+repo) && (r.Until.IsZero() || now.Before(r.Until)) &&
			slices.ContainsFunc(r.Authors, func(a string) bool { return strings.EqualFold(a, author) }) {
			return true
		}
	}
	return false
}

// withAutoAsked reads a PR a rule covers as asked of the user until its
// first round, so AutoStart accepts it and a round starts without a review
// request. After that, pushes and replies start rounds as they do once
// GitHub clears a real request.
func withAutoAsked(prs []EllyPR, rules []AutoApproveRule, l *Ledger, now time.Time) ([]EllyPR, error) {
	if len(rules) == 0 {
		return prs, nil
	}
	out := slices.Clone(prs)
	for i, p := range out {
		if p.requested() || !autoApproves(rules, p.RepoOwner, p.RepoName, p.Author, now) {
			continue
		}
		pr, err := ParseTarget(p.Url)
		if err != nil {
			continue
		}
		ran, err := l.HasRounds(pr)
		if err != nil {
			return nil, err
		}
		if !ran {
			asked := askedRequested
			out[i].Asked = &asked
		}
	}
	return out, nil
}

// autoApproveBody is the approval's review text: an approval under the
// user's login must not read as the user's own reading of the PR.
func autoApproveBody(sha string) string {
	return fmt.Sprintf("Approved automatically: an unattended claude-review round at %.9s left nothing open. No human has read this PR at this commit. A `%s` label stops this.\n\n--claude", sha, noAutoApproveLabel)
}

// autoApprove spends, as a click would, each live Approve token on a PR a
// rule covers, after GitHub confirms the author, every commit author, the
// head and that no no-auto-approve label is set. The click's own gates
// (window, mention, pending dismissal, the token's state) apply unchanged,
// since it goes through the click's code. What it holds back stays an
// Approve row for the user; each reason is said once in the journal.
func autoApprove(d Deps, cfg Config, now time.Time) {
	if len(cfg.AutoApprove) == 0 {
		return
	}
	l, err := OpenLedger(LedgerPath(d.StateDir))
	if err != nil {
		fmt.Fprintln(d.Stderr, "claude-review auto-approve:", err)
		return
	}
	defer func() { _ = l.Close() }()
	live, err := l.LiveTokens()
	if err != nil {
		fmt.Fprintln(d.Stderr, "claude-review auto-approve:", err)
		return
	}
	for _, t := range live {
		if !repoRuled(cfg.AutoApprove, t.PR, now) {
			continue
		}
		if why := autoApproveRefusal(d.Gh, cfg.AutoApprove, t.PR, t.Sha, now); why != "" {
			sayHeldOnce(d, l, t, why)
			continue
		}
		approveWithTokenAs(d, cfg, t.PR, t.Sha, t.Token.String(), originTick, autoApproveBody(t.Sha))
	}
}

// sayHeldOnce writes why t stays the user's to the journal, once per PR,
// head and reason: tick reads it again every pass.
func sayHeldOnce(d Deps, l *Ledger, t approveOffer, why string) {
	key, said := metaAutoHeldPrefix+t.PR.URL(), t.Sha+" "+why
	if last, err := l.Meta(key); err == nil && last == said {
		return
	}
	fmt.Fprintf(d.Stderr, "claude-review auto-approve: %s at %.9s stays the user's: %s\n", t.PR.URL(), t.Sha, why)
	if err := l.SetMeta(key, said); err != nil {
		fmt.Fprintln(d.Stderr, "claude-review auto-approve:", err)
	}
}

// metaAutoHeldPrefix keys the last held-back reason said for a PR.
const metaAutoHeldPrefix = "auto-approve-held "

// repoRuled: some rule in force at now names pr's repo.
func repoRuled(rules []AutoApproveRule, pr PR, now time.Time) bool {
	return slices.ContainsFunc(rules, func(r AutoApproveRule) bool {
		return strings.EqualFold(r.Repo, pr.Owner+"/"+pr.Repo) && (r.Until.IsZero() || now.Before(r.Until))
	})
}

// autoApproveRefusal reads pr from GitHub and says why tick may not
// approve it at sha, or "" when it may.
func autoApproveRefusal(gh Gh, rules []AutoApproveRule, pr PR, sha string, now time.Time) string {
	api := fmt.Sprintf("repos/%s/%s/pulls/%d", pr.Owner, pr.Repo, pr.Number)
	// The jq program's leading comment names the call for the tests' fakes.
	out, err := gh("api", api, "--jq", "# auto-approve-facts\n[.user.login, .head.sha, .state, ([.labels[].name] | join(\",\"))] | @tsv")
	if err != nil {
		return "reading the PR: " + err.Error()
	}
	f := strings.Split(strings.TrimRight(out, "\n"), "\t")
	if len(f) != 4 {
		return fmt.Sprintf("unreadable PR facts %q", out)
	}
	author, head, state, labels := f[0], f[1], f[2], f[3]
	switch {
	case state != prOpen:
		return "the PR is " + state
	case head != sha:
		return "the head moved to " + head
	case slices.Contains(strings.Split(labels, ","), noAutoApproveLabel):
		return "labelled " + noAutoApproveLabel
	case !autoApproves(rules, pr.Owner, pr.Repo, author, now):
		return "no rule covers its author " + author
	}
	commits, err := gh("api", "--paginate", api+"/commits", "--jq", `.[] | .author.login // ""`)
	if err != nil {
		return "reading its commits: " + err.Error()
	}
	// One line per commit; an unlinked author is an empty line, so trim
	// only the final newline.
	for _, a := range strings.Split(strings.TrimSuffix(commits, "\n"), "\n") {
		if !autoApproves(rules, pr.Owner, pr.Repo, a, now) {
			if a == "" {
				return "a commit GitHub links to no account"
			}
			return "a commit by " + a
		}
	}
	return ""
}

// approveOffer is an unspent Approve token: a row that offers Approve now.
type approveOffer struct {
	PR    PR
	Sha   string
	Token ids.Token
}

// LiveTokens lists the unspent Approve tokens, newest per PR and sha.
func (l *Ledger) LiveTokens() ([]approveOffer, error) {
	rows, err := l.db.Query(`select pr, sha, max(rowid) from tokens where used = 0 group by pr, sha`)
	if err != nil {
		return nil, err
	}
	type key struct{ pr, sha string }
	var keys []key
	for rows.Next() {
		var k key
		var id int64
		if err := rows.Scan(&k.pr, &k.sha, &id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		keys = append(keys, k)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	var out []approveOffer
	for _, k := range keys {
		pr, err := ParseTarget(k.pr)
		if err != nil {
			continue
		}
		tok, ok, err := l.TokenFor(pr, k.sha)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, approveOffer{PR: pr, Sha: k.sha, Token: tok})
		}
	}
	return out, nil
}

// HasRounds says whether any round of pr was ever recorded.
func (l *Ledger) HasRounds(pr PR) (bool, error) {
	var n int
	err := l.db.QueryRow(`select count(*) from rounds where pr = ?`, pr.URL()).Scan(&n)
	return n > 0, err
}
