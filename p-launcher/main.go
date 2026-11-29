// p-launcher: one hotkey opens any ~/p project in a Claude Code terminal,
// shows whose turn it is per project (you, Claude, a reviewer), and reports
// weekly on how many things to run at once.
//
// Subcommands are porcelain (menu, open, create, archive, report) and
// plumbing (list, hook, session-brief, links refresh, tend, desktop). State
// lives in one SQLite file under XDG data; nothing is stored under ~/p.
package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// hintError carries a self-healing instruction alongside the failure.
type hintError struct {
	msg, hint string
	cause     error
}

func (e *hintError) Error() string { return e.msg + ". " + e.hint }
func (e *hintError) Unwrap() error { return e.cause }

// usage rejects an invocation and records it: the notification alone never
// said which arguments were wrong or which session passed them.
// usageText is the one-line synopsis, "usage: " then every verb separated by
// " | ". printHelp splits it on that separator, so a new verb is added here
// and nowhere else.
const usageText = "usage: p-launcher list [--all] | open <ns/name> | create <ns/name> [--no-open] | describe <ns/name> <text> | rename <ns/name> <new-name> | adopt <ns/name> <cwd-prefix> | archive <ns/name> [--reason done|scrapped|deprioritized|elsewhere] | link add <ns/name> <url> | wiki-auto <ns/name> [on|off] | links refresh | links seen <ns/name> | menu [--toggle-key KEY] | hook | session-brief | desktop lock|unlock | tend [--dry-run] [--max N] | wait <pr-url> checks|review|merge <next step> | wait list | kv get <key> | kv set <key> <value> | backup [DIR] | brief [--dry-run] [--force] [--show] | report [--demo] [--range 7d|30d|90d] [--theme dark|light] [--out DIR] [--open] | help"

// usage rejects an invocation and records it: the notification alone never
// said which arguments were wrong or which session passed them.
func usage(args []string) error {
	logUsage(args)
	return errors.New(usageText)
}

// printHelp writes the verbs one per line to stdout and is the only path that
// treats a request for the synopsis as success. Everything else that reaches
// the usage text is a failure the caller has to see as one.
func printHelp(w io.Writer) {
	verbs := strings.Split(strings.TrimPrefix(usageText, "usage: p-launcher "), " | ")
	fmt.Fprintln(w, "usage: p-launcher <verb> [args]")
	for _, v := range verbs {
		fmt.Fprintln(w, "  "+v)
	}
}

func main() {
	defer func() {
		if r := recover(); r != nil {
			msg := fmt.Sprintf("panic: %v", r)
			fmt.Fprintf(os.Stderr, "p-launcher: %s\n%s", msg, debug.Stack())
			notify(msg)
			os.Exit(2)
		}
	}()
	if err := run(os.Args[1:]); err != nil {
		report(err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return usage(args)
	}
	cmd := args[0]
	// A request for the synopsis is not a failure: print it and exit 0, or
	// every session that guesses at --help gets a sticky critical
	// notification carrying the same text it asked for.
	if cmd == "help" || cmd == "--help" || cmd == "-h" {
		printHelp(os.Stdout)
		return nil
	}
	// Validate the subcommand and its arity before touching the store, so a
	// typo'd subcommand never opens (and possibly migrates) the DB.
	toggleKey := ""
	var ro reportOpts
	var archiveReason string
	listAll, tendDry, tendMax, createNoOpen := false, false, 2, false
	briefDry, briefForce, briefShow := false, false, false
	switch cmd {
	case "list":
		listAll = len(args) == 2 && args[1] == "--all"
		if len(args) > 2 || (len(args) == 2 && !listAll) {
			return usage(args)
		}
	case "create":
		createNoOpen = len(args) == 3 && args[2] == "--no-open"
		if len(args) != 2 && !createNoOpen {
			return usage(args)
		}
	case "describe":
		if len(args) != 3 {
			return usage(args)
		}
	case "rename":
		if len(args) != 3 {
			return usage(args)
		}
	case "wiki-auto":
		if len(args) != 2 && !(len(args) == 3 && (args[2] == "on" || args[2] == "off")) {
			return usage(args)
		}
	case "adopt":
		if len(args) != 3 {
			return usage(args)
		}
	case "archive":
		switch {
		case len(args) == 2:
			archiveReason = "done"
		case len(args) == 4 && args[2] == "--reason" && args[3] != "":
			archiveReason = args[3]
		default:
			return usage(args)
		}
	case "link":
		if len(args) != 4 || args[1] != "add" {
			return usage(args)
		}
	case "links":
		switch {
		case len(args) == 2 && args[1] == "refresh":
		case len(args) == 3 && args[1] == "seen":
		default:
			return usage(args)
		}
	case "desktop":
		if len(args) != 2 || (args[1] != "lock" && args[1] != "unlock") {
			return usage(args)
		}
	case "tend":
		for i := 1; i < len(args); i++ {
			switch {
			case args[i] == "--dry-run":
				tendDry = true
			case args[i] == "--max" && i+1 < len(args):
				n, err := strconv.Atoi(args[i+1])
				if err != nil || n < 0 {
					return usage(args)
				}
				tendMax = n
				i++
			default:
				return usage(args)
			}
		}
	case "wait":
		if !(len(args) == 2 && args[1] == "list") && len(args) < 4 {
			return usage(args)
		}
	case "ctx":
		if len(args) != 2 {
			return usage(args)
		}
	case "kv":
		if !(len(args) == 3 && args[1] == "get") && !(len(args) == 4 && args[1] == "set") {
			return usage(args)
		}
	case "backup":
		if len(args) > 2 {
			return usage(args)
		}
	case "brief":
		for i := 1; i < len(args); i++ {
			switch args[i] {
			case "--dry-run":
				briefDry = true
			case "--force":
				briefForce = true
			case "--show":
				briefShow = true
			default:
				return usage(args)
			}
		}
	case "menu":
		switch {
		case len(args) == 1:
		case len(args) == 3 && args[1] == "--toggle-key" && args[2] != "":
			toggleKey = args[2]
		default:
			return usage(args)
		}
	case "open":
		if len(args) != 2 {
			return usage(args)
		}
	case "hook", "session-brief":
		if len(args) != 1 {
			return usage(args)
		}
	case "report":
		var err error
		if ro, err = parseReportFlags(args[1:], os.Stderr); err != nil {
			return err
		}
	default:
		return usage(args)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	root := filepath.Join(home, "p")
	dbPath := filepath.Join(dataDir(home), "p-launcher", "p.db")
	if cmd == "report" && ro.demo {
		return runReport(ro, nil, root, filepath.Dir(dbPath), os.Stdout) // no DB needed
	}

	s, err := OpenStore(dbPath)
	if err != nil {
		return &hintError{msg: err.Error(), hint: "move " + dbPath + " aside and rerun; only selection history is lost", cause: err}
	}
	defer s.Close()

	if cmd != "hook" && cmd != "session-brief" && cmd != "desktop" {
		// sessions whose claude process is gone stop counting as live; both
		// hook paths skip this to stay cheap, and session-brief runs
		// synchronously on the session-start path where it would be felt
		if _, err := s.ReapDead(func(pid int) bool { return isClaude(procRoot, pid) }); err != nil {
			return err
		}
	}

	switch cmd {
	case "list":
		return list(s, root, os.Stdout, listAll)
	// ctx is called by claude/statusline.sh, which is the only place the context
	// percentage exists - the hook payload carries no context fields at all. It
	// fires from a statusline render, so it must stay silent and cheap: a cwd
	// outside ~/p writes nothing rather than erroring.
	case "ctx":
		pct, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("ctx takes a percentage, got %q", args[1])
		}
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		path := projectPathFor(root, cwd)
		if path == "" {
			return nil
		}
		return s.RecordContext(path, pct)
	case "create":
		dir, err := Create(s, root, args[1])
		if err != nil {
			return err
		}
		if createNoOpen {
			fmt.Println(dir)
			return nil
		}
		return Open(s, root, args[1])
	case "describe":
		return s.SetDescription(args[1], args[2])
	case "rename":
		np, err := Rename(s, root, args[1], args[2])
		if err != nil {
			return err
		}
		fmt.Println(np)
		return nil
	case "wiki-auto":
		if len(args) == 3 {
			return setWikiAuto(root, args[1], args[2] == "on")
		}
		on, err := wikiAuto(root, args[1])
		if err != nil {
			return err
		}
		fmt.Println(map[bool]string{true: "on", false: "off"}[on])
		return nil
	case "adopt":
		// attribute events a session recorded before its folder was a project
		// (cwd outside ~/p) to that project; prints how many moved
		n, err := s.AdoptEvents(args[1], args[2])
		if err != nil {
			return err
		}
		fmt.Printf("%d events attributed to %s\n", n, args[1])
		return nil
	case "archive":
		cl, err := Archive(s, root, args[1], archiveReason, copyqCopy)
		if err != nil {
			return err
		}
		fmt.Print(cl.Text())
		notifyInfo(cl.Text())
		return nil
	case "link":
		return s.AddLink(args[2], args[3])
	case "links":
		if args[1] == "seen" {
			// Only something that actually checked GitHub may call this: it
			// narrows the brief's "changed since" window. /catchup does, after
			// its `gh pr view` pass. /handoff must not.
			return s.SetLinksSeen(args[2], time.Now())
		}
		// Remote failures are counted, not fatal: the timer retries.
		res, err := refreshLinks(s, realLinkDeps(root))
		if err != nil {
			return err
		}
		fmt.Println(res)
		return nil
	case "desktop":
		// Screen lock/unlock from the i3 xss-lock wrapper; the report's away
		// detection reads these (session_id "desktop", no project).
		return s.RecordSessionEvent(SessionEvent{SessionID: desktopSession, Kind: args[1]})
	case "tend":
		deps := tendDeps{now: time.Now(), notify: notifyInfo, checks: ghChecks, launch: func(dir, tag, prompt string) error {
			cmd, err := launch(dir, tag, prompt, "tend")
			if err != nil {
				return err
			}
			go func() { _ = cmd.Wait() }()
			return nil
		}}
		return runTend(s, root, tendDry, tendMax, deps, ghLastComment, os.Stdout)
	case "wait":
		if args[1] == "list" {
			return listWaits(s, time.Now(), os.Stdout)
		}
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		path, err := addWait(s, root, cwd, args[1], args[2], strings.Join(args[3:], " "), ghChecks, time.Now())
		if err != nil {
			return err
		}
		fmt.Printf("Waiting on %s %s for %s. tend checks every 10 minutes: with no session open here it starts a fresh one with your next step, otherwise it notifies. End your turn now; if context is high, run the handoff skill first.\n", args[1], args[2], path)
		return nil
	case "backup":
		// nightly from the systemd timer; the dated copies live under ~/p so
		// the Drive sync carries them, the live DB never does
		dir := filepath.Join(root, "personal", "p-launcher", "backup")
		if len(args) == 2 {
			dir = args[1]
		}
		path, err := Backup(s, dir, 7, time.Now())
		if err != nil {
			return err
		}
		fmt.Println(path)
		return nil
	case "brief":
		if briefShow {
			out, at, err := s.LatestBrief()
			if err != nil {
				return err
			}
			fmt.Print(briefText(out, at))
			return nil
		}
		// one run a day: the timer fires in the morning, a second call is a
		// no-op unless forced
		last, err := s.kvGet("brief.last_run")
		if err != nil {
			return err
		}
		now := time.Now()
		if !briefDry && !briefForce && !briefDue(last, now) {
			fmt.Println("brief already run today; --force to run again, --show to read it")
			return nil
		}
		deps := briefDeps{now: now, me: ghLogin(), elly: ellyRead, ask: askClaude, notify: notifyInfo}
		if err := runBrief(s, deps, briefDry, filepath.Dir(dbPath), os.Stdout); err != nil {
			return err
		}
		if briefDry {
			return nil
		}
		return s.kvSet("brief.last_run", now.UTC().Format(time.RFC3339))
	case "kv":
		if args[1] == "get" {
			v, err := s.kvGet(args[2])
			if err != nil {
				return err
			}
			fmt.Println(v)
			return nil
		}
		return s.kvSet(args[2], args[3])
	case "open":
		return Open(s, root, args[1])
	case "menu":
		return menu(s, root, toggleKey, filepath.Join(filepath.Dir(dbPath), "icons"))
	case "report":
		return runReport(ro, s, root, filepath.Dir(dbPath), os.Stdout)
	case "hook":
		// Claude Code runs this on every hook event with JSON on stdin. It
		// must never slow or fail a session: log to stderr and exit 0. Nothing
		// goes to stdout, which Claude Code would inject into the session.
		if err := hook(s, root, os.Stdin); err != nil {
			fmt.Fprintln(os.Stderr, "p-launcher hook:", err)
		}
		return nil
	case "session-brief":
		// The other half of the SessionStart hook, and the opposite of "hook"
		// above: this one exists to write to stdout, so it must be registered
		// synchronously (an async hook's stdout is discarded). Still exit 0
		// and print nothing on failure - a brief is a convenience, and a
		// session that cannot start is not.
		cwd, fromHook := hookCwd(os.Stdin)
		if err := briefSession(s, root, cwd, fromHook, time.Now(), os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "p-launcher session-brief:", err)
		}
		return nil
	}
	panic("unreachable: cmd validated above")
}

func dataDir(home string) string {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return x
	}
	return filepath.Join(home, ".local", "share")
}

// report writes the error to stderr (the journal, via systemd-cat) and
// raises a desktop notification - unless a claude session made the call, in
// which case stderr is already a tool result that session reads, and the
// notification is a sticky duplicate on a desktop nobody was looking at. The
// hotkey path keeps it: there, stderr goes to the journal and nowhere a
// person will see it.
func report(err error) {
	fmt.Fprintln(os.Stderr, "p-launcher:", err)
	if claudePID(procRoot, os.Getpid()) == 0 {
		notify(err.Error())
	}
}

// notify raises a critical desktop notification for a failure, with body.
// dunst renders the body as Pango markup, so it is HTML-escaped first. A
// notify-send failure is logged next to the original error, never instead
// of it.
func notify(body string) {
	notifySend("critical", "Failed", body)
}

// notifyInfo raises a low-urgency, non-error desktop notification, e.g. a
// typed menu entry that matched no project. The one line is the summary;
// the app name already says p-launcher.
func notifyInfo(text string) {
	notifySend("low", text, "")
}

// notifySend raises a desktop notification, or appends it to the file named
// by P_LAUNCHER_NOTIFY_LOG when set: development runs and tests against a
// copy of the live DB must never reach the user's desktop, the same way
// golden tests keep rofi inside Xvfb.
func notifySend(urgency, title, body string) {
	if log := os.Getenv("P_LAUNCHER_NOTIFY_LOG"); log != "" {
		f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			fmt.Fprintln(os.Stderr, "p-launcher: notify log:", err)
			return
		}
		defer f.Close()
		fmt.Fprintf(f, "%s\t%s\t%s\n", urgency, title, strings.ReplaceAll(body, "\n", " "))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, nerr := runCmd(ctx, "notify-send", "-u", urgency, "-a", "p-launcher", html.EscapeString(title), html.EscapeString(body)); nerr != nil {
		fmt.Fprintln(os.Stderr, "p-launcher: notify-send also failed:", nerr)
	}
}
