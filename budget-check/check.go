package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type budget struct {
	kind, key string
	limit     float64 // lines, seconds or bytes
}

// parseBudgets reads "kind key limit" lines. Anything malformed is an error,
// not a skipped line: a budget that silently stopped applying is the failure
// this program exists to prevent.
func parseBudgets(text string) ([]budget, error) {
	var out []budget
	seen := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 3 {
			return nil, fmt.Errorf("budgets line %d: want \"kind key limit\", got %q", i+1, line)
		}
		b := budget{kind: f[0], key: f[1]}
		var err error
		switch b.kind {
		case "lines":
			var n int
			n, err = strconv.Atoi(f[2])
			b.limit = float64(n)
		case "cpu":
			var d time.Duration
			d, err = time.ParseDuration(f[2])
			b.limit = d.Seconds()
		case "mem", "disk":
			b.limit, err = parseSize(f[2])
			if b.kind == "disk" && b.key != "tmp-pack" && b.key != "docker-reclaimable" {
				err = fmt.Errorf("unknown disk budget %q", b.key)
			}
		default:
			err = fmt.Errorf("unknown kind %q", b.kind)
		}
		if err != nil {
			return nil, fmt.Errorf("budgets line %d: %v", i+1, err)
		}
		if seen[b.kind+" "+b.key] {
			return nil, fmt.Errorf("budgets line %d: %s %s given twice", i+1, b.kind, b.key)
		}
		seen[b.kind+" "+b.key] = true
		out = append(out, b)
	}
	return out, nil
}

// parseSize reads both spellings in play: binary K/M/G/T (budgets, and
// systemd's "memory peak") and docker's decimal kB/MB/GB/TB.
func parseSize(s string) (float64, error) {
	m := regexp.MustCompile(`^([\d.]+)\s*([KMGT]?i?B?|kB)$`).FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("bad size %q", s)
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, fmt.Errorf("bad size %q", s)
	}
	unit := m[2]
	base := 1024.0
	if strings.HasSuffix(unit, "B") && !strings.HasSuffix(unit, "iB") && len(unit) == 2 {
		base = 1000 // docker: kB, MB, GB, TB
	}
	switch strings.ToUpper(unit[:min(1, len(unit))]) {
	case "K":
		v *= base
	case "M":
		v *= base * base
	case "G":
		v *= base * base * base
	case "T":
		v *= base * base * base * base
	}
	return v, nil
}

type unitRun struct{ cpu, mem float64 }

type diskValue struct {
	bytes int64
	err   string
}

type measurements struct {
	lines map[string]int       // identifier -> journal lines
	runs  map[string][]unitRun // service -> one entry per run
	disk  map[string]diskValue
}

var consumed = regexp.MustCompile(`^(\S+?)\.service: Consumed (.+?) CPU time\b.*?(?:, ([\d.]+[BKMGT]) memory peak)?\.?$`)

// readJournal counts lines per identifier and collects systemd's per-run
// "Consumed" summaries. It reads `journalctl -o json` line by line, so a
// day of journal never sits in memory at once.
func readJournal(r io.Reader) measurements {
	m := measurements{lines: map[string]int{}, runs: map[string][]unitRun{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var e struct {
			Ident   string          `json:"SYSLOG_IDENTIFIER"`
			Message json.RawMessage `json:"MESSAGE"`
		}
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		m.lines[normIdent(e.Ident)]++
		var msg string
		if json.Unmarshal(e.Message, &msg) != nil {
			continue // binary messages arrive as byte arrays
		}
		if c := consumed.FindStringSubmatch(msg); c != nil {
			u := c[1]
			if i := strings.IndexByte(u, '@'); i >= 0 {
				u = u[:i]
			}
			var rr unitRun
			rr.cpu = systemdSeconds(c[2])
			if c[3] != "" {
				rr.mem, _ = parseSize(c[3])
			}
			m.runs[u] = append(m.runs[u], rr)
		}
	}
	return m
}

var storeHash = regexp.MustCompile(`^[a-z0-9]{32}-`)

// normIdent makes an identifier stable across nix builds: a wrapped script
// logs as "<store hash>-p-launcher-links", a store-path binary as its full
// path, and both change on every rebuild.
func normIdent(s string) string {
	if strings.HasPrefix(s, "/nix/store/") {
		s = filepath.Base(s)
	}
	s = storeHash.ReplaceAllString(s, "")
	if s == "" {
		return "?"
	}
	return s
}

// systemdSeconds reads systemd's timespan: "3min 8.926s", "188ms", "1h 2min".
func systemdSeconds(s string) float64 {
	var t float64
	for _, f := range strings.Fields(s) {
		m := regexp.MustCompile(`^([\d.]+)(us|ms|s|min|h|d)$`).FindStringSubmatch(f)
		if m == nil {
			continue
		}
		v, _ := strconv.ParseFloat(m[1], 64)
		t += v * map[string]float64{"us": 1e-6, "ms": 1e-3, "s": 1, "min": 60, "h": 3600, "d": 86400}[m[2]]
	}
	return t
}

// tmpPackBytes sums the tmp_* files in the pack directory of every clone
// under the roots, to the same depth git-freshen searches.
func tmpPackBytes(roots []string) int64 {
	var total int64
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && d.Name() == ".git" {
				entries, _ := filepath.Glob(filepath.Join(path, "objects", "pack", "tmp_*"))
				for _, e := range entries {
					if info, err := fsStat(e); err == nil {
						total += info
					}
				}
				return filepath.SkipDir
			}
			if d.IsDir() && strings.Count(strings.TrimPrefix(path, root), string(filepath.Separator)) >= 5 {
				return filepath.SkipDir
			}
			return nil
		})
	}
	return total
}

// dockerReclaimable sums the Reclaimable column of `docker system df
// --format '{{json .}}'`, whose values read like "13.1GB (82%)".
func dockerReclaimable(out string) (int64, error) {
	var total float64
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		var row struct{ Reclaimable string }
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return 0, fmt.Errorf("docker system df: %v", err)
		}
		v, err := parseSize(strings.Fields(row.Reclaimable + " ")[0])
		if err != nil {
			return 0, fmt.Errorf("docker system df: %v", err)
		}
		total += v
		n++
	}
	if n == 0 {
		return 0, fmt.Errorf("docker system df printed nothing")
	}
	return int64(total), nil
}

type row struct {
	b        budget
	measured float64
	runs     int // cpu/mem: runs the median was taken over
	err      string
	over     bool
}

func (r row) String() string {
	if r.err != "" {
		return fmt.Sprintf("%s %s: could not measure: %s", r.b.kind, r.b.key, r.err)
	}
	if (r.b.kind == "cpu" || r.b.kind == "mem") && r.runs == 0 {
		return fmt.Sprintf("%s %s: no runs in the window, budget %s", r.b.kind, r.b.key, format(r.b.kind, r.b.limit))
	}
	what := ""
	if r.runs > 0 {
		what = fmt.Sprintf(" (median of %d runs)", r.runs)
	}
	return fmt.Sprintf("%s %s: %s%s, budget %s", r.b.kind, r.b.key, format(r.b.kind, r.measured), what, format(r.b.kind, r.b.limit))
}

func format(kind string, v float64) string {
	switch kind {
	case "lines":
		return fmt.Sprintf("%d lines", int(v))
	case "cpu":
		return fmt.Sprintf("%.1fs", v)
	default:
		switch {
		case v >= 1<<30:
			return fmt.Sprintf("%.1fG", v/(1<<30))
		case v >= 1<<20:
			return fmt.Sprintf("%.0fM", v/(1<<20))
		default:
			return fmt.Sprintf("%.0fK", v/(1<<10))
		}
	}
}

// evaluate turns budgets and measurements into one row per budget, plus one
// per identifier the wildcard line budget covers. CPU and memory are judged
// on the median run, so the handful of runs before a fix landed, or one
// legitimately heavy run, do not trip a budget the other hundred keep.
func evaluate(budgets []budget, m measurements) []row {
	var rows []row
	named := map[string]bool{}
	var wildcard *budget
	for i, b := range budgets {
		switch b.kind {
		case "lines":
			if b.key == "*" {
				wildcard = &budgets[i]
				continue
			}
			named[b.key] = true
			n := m.lines[b.key]
			rows = append(rows, row{b: b, measured: float64(n), over: float64(n) > b.limit})
		case "cpu", "mem":
			rs := m.runs[b.key]
			if len(rs) == 0 {
				rows = append(rows, row{b: b})
				continue
			}
			var vs []float64
			for _, r := range rs {
				if b.kind == "cpu" {
					vs = append(vs, r.cpu)
				} else {
					vs = append(vs, r.mem)
				}
			}
			med := median(vs)
			rows = append(rows, row{b: b, measured: med, runs: len(rs), over: med > b.limit})
		case "disk":
			d, ok := m.disk[b.key]
			switch {
			case !ok:
				rows = append(rows, row{b: b, err: "not measured", over: true})
			case d.err != "":
				rows = append(rows, row{b: b, err: d.err, over: true})
			default:
				rows = append(rows, row{b: b, measured: float64(d.bytes), over: float64(d.bytes) > b.limit})
			}
		}
	}
	if wildcard != nil {
		var idents []string
		for id := range m.lines {
			if !named[id] {
				idents = append(idents, id)
			}
		}
		sort.Strings(idents)
		for _, id := range idents {
			n := m.lines[id]
			if float64(n) > wildcard.limit {
				rows = append(rows, row{b: budget{kind: "lines", key: id, limit: wildcard.limit}, measured: float64(n), over: true})
			}
		}
	}
	return rows
}

func median(vs []float64) float64 {
	s := append([]float64(nil), vs...)
	sort.Float64s(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

func printReport(w io.Writer, rows []row, m measurements) {
	for _, r := range rows {
		mark := "ok  "
		if r.over {
			mark = "OVER"
		}
		fmt.Fprintf(w, "%s %s\n", mark, r)
	}
	type kv struct {
		k string
		v int
	}
	var top []kv
	for k, v := range m.lines {
		top = append(top, kv{k, v})
	}
	sort.Slice(top, func(i, j int) bool { return top[i].v > top[j].v || (top[i].v == top[j].v && top[i].k < top[j].k) })
	fmt.Fprintln(w, "\njournal lines by identifier:")
	for i, t := range top {
		if i == 15 {
			break
		}
		fmt.Fprintf(w, "  %7d %s\n", t.v, t.k)
	}
}

func fsStat(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
