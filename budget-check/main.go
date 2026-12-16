// budget-check compares what the user's background jobs cost over the last
// day with a checked-in budget, and says so only when something is over.
//
// It exists because the costs it watches grow silently. On 2026-12-16 one
// timer was writing ~45k journal lines a day, another took 3 CPU-minutes an
// hour, and failed fetches had left 26G of temp files in clones; none of it
// had failed anything, so nothing had said a word for a month. A budget turns
// each of those into a failure on the day it starts, and lowering a budget
// after every fix (see budgets.txt) keeps the fix from quietly coming undone.
//
// It measures and reports; it repairs nothing. A repair belongs in the tool
// that owns the mess, where it can be proven safe (git-freshen removes its own
// tmp_pack files), not in a generic sweeper.
package main

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed budgets.txt
var defaultBudgets string

const usage = `budget-check [--report] [--since DURATION] [--budgets FILE]

Compare the last day of the user journal, and two kinds of disk use, with the
budgets in budgets.txt (embedded; --budgets reads another file). Prints
nothing and exits 0 when everything is within budget. Otherwise prints one
line per violation, raises one desktop notification listing them, and exits
1. A budgeted value that cannot be measured is a violation too.

--report prints every budget with its measured value, and the identifiers
with the most journal lines, instead; it never notifies.
--since sets the window (default 24h).
`

// roots are where clones live, relative to $HOME; the same ones git-freshen
// walks.
var roots = []string{"code", "p"}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, notify, measure))
}

func run(args []string, stdout io.Writer, notify func(string), measure func([]budget, time.Duration) (measurements, error)) int {
	report, since, budgetFile := false, 24*time.Hour, ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--report":
			report = true
		case a == "--since" && i+1 < len(args):
			d, err := time.ParseDuration(args[i+1])
			if err != nil {
				return die("--since: %v", err)
			}
			since, i = d, i+1
		case a == "--budgets" && i+1 < len(args):
			budgetFile, i = args[i+1], i+1
		case a == "--help" || a == "-h":
			fmt.Fprint(stdout, usage)
			return 0
		default:
			return die("unknown argument %s (see --help)", a)
		}
	}
	text := defaultBudgets
	if budgetFile != "" {
		b, err := os.ReadFile(budgetFile)
		if err != nil {
			return die("%v", err)
		}
		text = string(b)
	}
	budgets, err := parseBudgets(text)
	if err != nil {
		return die("%v", err)
	}

	m, err := measure(budgets, since)
	if err != nil {
		return die("%v", err)
	}
	rows := evaluate(budgets, m)
	if report {
		printReport(stdout, rows, m)
		return 0
	}
	var over []string
	for _, r := range rows {
		if r.over {
			over = append(over, r.String())
		}
	}
	if len(over) == 0 {
		return 0
	}
	for _, l := range over {
		fmt.Fprintln(stdout, l)
	}
	notify(strings.Join(over, "\n"))
	return 1
}

// measure collects only what the budgets ask about, so a machine without
// docker is not asked about docker.
func measure(budgets []budget, since time.Duration) (measurements, error) {
	cmd := exec.Command("journalctl", "--user", "--since", "-"+fmt.Sprintf("%ds", int(since.Seconds())),
		"--output=json", "--output-fields=SYSLOG_IDENTIFIER,MESSAGE", "--no-pager")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return measurements{}, err
	}
	if err := cmd.Start(); err != nil {
		return measurements{}, fmt.Errorf("journalctl: %w", err)
	}
	m := readJournal(out)
	if err := cmd.Wait(); err != nil {
		return m, fmt.Errorf("journalctl: %w", err)
	}
	m.disk = map[string]diskValue{}
	home, _ := os.UserHomeDir()
	for _, b := range budgets {
		if b.kind != "disk" {
			continue
		}
		switch b.key {
		case "tmp-pack":
			var dirs []string
			for _, r := range roots {
				dirs = append(dirs, filepath.Join(home, r))
			}
			m.disk[b.key] = diskValue{bytes: tmpPackBytes(dirs)}
		case "docker-reclaimable":
			o, err := exec.Command("docker", "system", "df", "--format", "{{json .}}").Output()
			if err != nil {
				m.disk[b.key] = diskValue{err: "docker system df: " + firstLine(err)}
				continue
			}
			n, err := dockerReclaimable(string(o))
			if err != nil {
				m.disk[b.key] = diskValue{err: err.Error()}
				continue
			}
			m.disk[b.key] = diskValue{bytes: n}
		}
	}
	return m, nil
}

func notify(body string) {
	_ = exec.Command("notify-send", "--app-name=budget-check", "Over budget", body).Run()
}

func firstLine(err error) string {
	if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
		return strings.SplitN(strings.TrimSpace(string(ee.Stderr)), "\n", 2)[0]
	}
	return err.Error()
}

func die(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "budget-check: "+format+"\n", a...)
	return 2
}
