package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Tick health: every real tick, and the session check while the user is
// logged out, reports one status to elly, which shows anything but ok as a
// banner over the page (DECISIONS 2026-12-06). The note is always one of
// the fixed words below, never an error's text: gh's stderr goes into
// errors, and a URL or a token in it must not reach a page.

const (
	healthOK      = "ok"
	healthPaused  = "paused"
	healthHeld    = "held"
	healthFailing = "failing"
	healthAuth    = "auth"
)

const (
	noteHealthPaused  = "you were logged out, so GitHub could not be reached; a tick runs when you log in"
	noteHealthKeyring = "the login keyring is locked, so gh has no token; unlock it and the next tick retries"
	noteHealthAuth    = "GitHub refused the login for some calls; run gh auth status, and re-authorize SSO if an org asks"
	noteHealthTimeout = "GitHub did not answer in time"
	noteHealthAsked   = "elly does not say who is asked; update elly and claude-review together"
	noteHealthRepos   = "review_repos is empty; nothing runs"
	noteHealthOther   = "the tick failed; journalctl --user -u claude-review-tick says why"
)

// ellyMaxHealthTTL is elly's cap on a report's expiry (maxHealthTTL in its
// internal/server/health.go, pinned there by TestMaxHealthTTLLiteral). Every
// expiry sent, rowTTL, must stay under it or elly refuses the report.
const ellyMaxHealthTTL = 3 * time.Hour

var (
	errKeyringLocked   = errors.New("the login keyring is locked, so gh has no token")
	errAskedUnreadable = errors.New("elly sent no Asked this build reads; no review was planned")
	errNoReviewRepos   = errors.New("review_repos is empty; nothing to run")
)

// tickHealth is one report: a status and its fixed note.
type tickHealth struct {
	Status string
	Note   string
}

// healthOf is the report for a tick that ended with err, its gh calls
// counted in gh (nil when none ran). A refused login wins over everything,
// since nothing else can work until it is fixed; the breaker is "held" only
// when it is the sole error, so a failed stop of a duplicate worker joined
// to it still reads as failing.
func healthOf(err error, gh *ghCounter) tickHealth {
	switch {
	case errors.Is(err, errKeyringLocked):
		return tickHealth{healthAuth, noteHealthKeyring}
	case gh != nil && gh.auths > 0:
		return tickHealth{healthAuth, noteHealthAuth}
	case err == nil && (gh == nil || !gh.allTimedOut()):
		return tickHealth{healthOK, ""}
	}
	if cause, only := onlyBreaker(err); only {
		return tickHealth{healthHeld, strings.TrimPrefix(Hold{kind: holdBreaker, cause: cause}.note(), "paused: ")}
	}
	switch {
	case errors.Is(err, errGhTimeout), err == nil:
		return tickHealth{healthFailing, noteHealthTimeout}
	case errors.Is(err, errAskedUnreadable):
		return tickHealth{healthFailing, noteHealthAsked}
	case errors.Is(err, errNoReviewRepos):
		return tickHealth{healthFailing, noteHealthRepos}
	}
	return tickHealth{healthFailing, noteHealthOther}
}

// onlyBreaker: every error joined into err is the breaker's, and its cause.
func onlyBreaker(err error) (Cause, bool) {
	var cause Cause
	found, other := false, false
	var walk func(error)
	walk = func(e error) {
		if j, ok := e.(interface{ Unwrap() []error }); ok {
			for _, x := range j.Unwrap() {
				walk(x)
			}
			return
		}
		var b breakerErr
		if errors.As(e, &b) {
			cause, found = causeOf(b.reason), true
			return
		}
		other = true
	}
	if err != nil {
		walk(err)
	}
	return cause, found && !other
}

// ghAuthRefused: gh's error says GitHub refused the token (401), or an
// org's SAML or SSO enforcement refused it (403). /user is not org-scoped,
// so an SSO lapse shows only on the calls into that org.
func ghAuthRefused(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "http 401") || strings.Contains(s, "http 403") && (strings.Contains(s, "saml") || strings.Contains(s, "sso"))
}

// PutHealth reports h to elly, expiring past the next scheduled tick.
func (e Elly) PutHealth(h tickHealth, now time.Time) error {
	body, err := json.Marshal(map[string]string{
		"status":     h.Status,
		"note":       h.Note,
		"nextTickAt": nextTick(now).UTC().Format(time.RFC3339),
		"expiresAt":  now.Add(rowTTL(now)).UTC().Format(time.RFC3339),
	})
	if err != nil {
		return err
	}
	return e.send(http.MethodPut, e.Base+"/api/v0/sources/"+annotationSource+"/health", body)
}

// reportHealth sends h and says in the journal when elly did not take it;
// a report is never what fails a tick.
// Without a runtime directory elly writes no token (its
// -annotation-token-file default), so there is nobody to report to.
func reportHealth(d Deps, cfg Config, h tickHealth) {
	if d.RuntimeDir == "" {
		return
	}
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	e := Elly{Base: cfg.EllyURL, TokenFile: ellyTokenFile(d.RuntimeDir), HTTP: &http.Client{Timeout: probeTimeout}}
	if err := e.PutHealth(h, now()); err != nil {
		fmt.Fprintln(d.Stderr, "claude-review tick: could not report health to elly:", err)
	}
}

// probeTimeout bounds each desktop probe (loginctl, busctl) and the health
// report: they answer in milliseconds, and a hung one must not hold a tick.
const probeTimeout = 5 * time.Second

// loggedOut: logind says the user has no open session. Only "closing" (a
// session ended, processes left, as with KillUserProcesses=false) and
// "offline" count; "lingering", "online", "active" and an unreadable answer
// let the tick run, so enabling linger later never pauses every tick.
func loggedOut(d Deps) bool {
	if d.Probe == nil {
		return false
	}
	out, err := d.Probe([]string{"loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=State", "--value"})
	if err != nil {
		return false
	}
	switch strings.TrimSpace(out) {
	case "closing", "offline":
		return true
	}
	return false
}

// keyringLocked: the login keyring answers that it is locked. The probe
// never starts a keyring daemon (--auto-start=no): one started here would
// hold a collection nothing unlocks. No answer means carry on.
func keyringLocked(d Deps) bool {
	if d.Probe == nil {
		return false
	}
	out, err := d.Probe([]string{"busctl", "--user", "--auto-start=no", "get-property", "org.freedesktop.secrets",
		"/org/freedesktop/secrets/collection/login", "org.freedesktop.Secret.Collection", "Locked"})
	return err == nil && strings.TrimSpace(out) == "b true"
}

// sessionCheck is `tick --session-check`, the tick unit's ExecCondition:
// exit 1 (systemd skips the run, unit-metrics records nothing) only when
// the user is logged out, after reporting paused; every other outcome,
// errors included, exits 0 and the tick runs as before.
func sessionCheck(d Deps, cfg Config, cfgErr error) int {
	if !loggedOut(d) {
		return 0
	}
	if cfgErr == nil {
		reportHealth(d, cfg, tickHealth{healthPaused, noteHealthPaused})
	}
	return 1
}
