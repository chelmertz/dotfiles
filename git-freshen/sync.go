package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Network use is the cost worth managing. The first version ran `git fetch
// --all --prune` in every checkout every hour: 272 checkouts, 46 of them
// clones of one repository with ~550 branches, each downloading every
// colleague's branch on its own. Now a run asks each distinct remote URL for
// its branch tips once (`ls-remote`, refs only, shared by every clone of that
// remote), and fetches into a clone only the branches it tracks, only when
// they moved. A clone nobody has used in activeWithin is visited once per
// idleCheckEvery instead of hourly.

const (
	activeWithin   = 14 * 24 * time.Hour
	idleCheckEvery = 24 * time.Hour
	// checkedFile, in the common git dir, records the last network check so
	// an idle clone is visited daily however often the timer fires.
	checkedFile = "git-freshen-checked"
	// reflogAction marks git-freshen's own HEAD moves, so they never count as
	// someone using the clone.
	reflogAction = "git-freshen"
	// refetchFile, in the common git dir, records the last --refetch repair.
	refetchFile  = "git-freshen-refetched"
	refetchEvery = 7 * 24 * time.Hour
	// tmpStaleAfter is well past the longest fetch: c.timeout, or ten times
	// it for a refetch.
	tmpStaleAfter = 12 * time.Hour
)

// lsRemote is one remote URL's branch tips and default branch, fetched at
// most once per run however many clones share the URL.
type lsRemote struct {
	once  sync.Once
	ok    bool
	why   string            // first line of git's complaint when !ok
	heads map[string]string // branch name -> sha
	head  string            // default branch name, "" if unknown
}

type remotes struct {
	mu sync.Mutex
	m  map[string]*lsRemote
}

func (rs *remotes) get(c config, repo, remote, url string) *lsRemote {
	rs.mu.Lock()
	if rs.m == nil {
		rs.m = map[string]*lsRemote{}
	}
	l, ok := rs.m[url]
	if !ok {
		l = &lsRemote{}
		rs.m[url] = l
	}
	rs.mu.Unlock()
	l.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, "git", "-C", repo, "ls-remote", "--symref", remote, "HEAD", "refs/heads/*").Output()
		if err != nil {
			l.why = "ls-remote: " + complaint(err)
			return
		}
		l.ok, l.heads = true, map[string]string{}
		for _, line := range strings.Split(string(out), "\n") {
			left, ref, found := strings.Cut(line, "\t")
			switch {
			case !found:
			case strings.HasPrefix(left, "ref: refs/heads/") && ref == "HEAD":
				l.head = strings.TrimPrefix(left, "ref: refs/heads/")
			case strings.HasPrefix(ref, "refs/heads/"):
				l.heads[strings.TrimPrefix(ref, "refs/heads/")] = left
			}
		}
	})
	return l
}

// due reports whether a clone gets a network check this run: someone moved
// HEAD in one of its checkouts within activeWithin, or its last check is
// older than idleCheckEvery.
func (c config) due(commonDir string, checkouts []string) bool {
	if info, err := os.Stat(filepath.Join(commonDir, checkedFile)); err != nil || c.now.Sub(info.ModTime()) >= idleCheckEvery {
		return true
	}
	for _, co := range checkouts {
		if t, ok := lastUse(co); !ok || c.now.Sub(t) < activeWithin {
			return true
		}
	}
	return false
}

// lastUse is the newest HEAD reflog entry git-freshen did not write: a
// commit, checkout, rebase, pull or reset by a person or their tools. File
// mtimes would not do, since a fast-forward rewrites the index and files too.
// No reflog at all answers "unknown", which callers treat as in use.
func lastUse(checkout string) (time.Time, bool) {
	// %gd with --date=unix is the entry's own time, "HEAD@{1734567890}"; %ct
	// would be the date of the commit it points at.
	out, ok := gitq(checkout, "log", "-g", "-n", "200", "--date=unix", "--format=%gd %gs", "HEAD")
	if !ok {
		return time.Time{}, false
	}
	for _, line := range strings.Split(out, "\n") {
		ts, msg, _ := strings.Cut(line, " ")
		if strings.HasPrefix(msg, reflogAction+":") {
			continue
		}
		sec, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(ts, "HEAD@{"), "}"), 10, 64)
		if err != nil {
			return time.Time{}, false
		}
		return time.Unix(sec, 0), true
	}
	// Only git-freshen's own entries, or none: untouched as far as the reflog
	// reaches, which is old enough.
	return time.Unix(0, 0), true
}

// sync brings a clone's remote-tracking refs up to date for the branches that
// matter here - every local branch's upstream, and each remote's default
// branch - and leaves the rest of the remote alone. A tracked branch the
// remote no longer has loses its tracking ref, which is what `fetch --prune`
// did and what makes a merged PR's branch read as [gone]. It reports false
// when any remote it needed could not be asked or fetched from, with git's
// reason.
func (c config) sync(repo string, rs *remotes) (bool, string) {
	c.removeStaleTmp(repo)
	want := map[string]map[string]bool{} // remote -> branches
	add := func(remote, branch string) {
		if want[remote] == nil {
			want[remote] = map[string]bool{}
		}
		if branch != "" {
			want[remote][branch] = true
		}
	}
	for _, line := range strings.Split(git(repo, "for-each-ref", "--format=%(upstream:remotename) %(upstream:remoteref)", "refs/heads"), "\n") {
		remote, ref, _ := strings.Cut(line, " ")
		if remote != "" && remote != "." && strings.HasPrefix(ref, "refs/heads/") {
			add(remote, strings.TrimPrefix(ref, "refs/heads/"))
		}
	}
	if _, ok := gitq(repo, "remote", "get-url", "origin"); ok {
		add("origin", "")
	}
	ok, why := true, ""
	for remote, branches := range want {
		url, found := gitq(repo, "remote", "get-url", remote)
		if !found {
			continue // a branch tracks a remote that was removed: nothing to ask
		}
		l := rs.get(c, repo, remote, url)
		if !l.ok {
			ok, why = false, remote+": "+l.why
			continue
		}
		if l.head != "" {
			branches[l.head] = true
		}
		var refspecs []string
		for b := range branches {
			tracking := "refs/remotes/" + remote + "/" + b
			local, _ := gitq(repo, "rev-parse", "--verify", "--quiet", tracking)
			sha, onRemote := l.heads[b]
			switch {
			case !onRemote && local != "":
				gitq(repo, "update-ref", "-d", tracking)
			case onRemote && sha != local:
				refspecs = append(refspecs, "+refs/heads/"+b+":"+tracking)
			}
		}
		if len(refspecs) > 0 {
			if err := c.fetchRefs(repo, remote, refspecs); err != "" {
				ok, why = false, remote+": "+err
			}
		}
	}
	return ok, why
}

// fetchRefs fetches the refspecs and returns "" or git's reason for failing.
//
// A pack that index-pack cannot resolve ("pack has 1 unresolved delta") means
// the clone told the server it had an object it cannot actually produce, so
// the server sent a thin pack against a base that is not there. Retrying the
// same negotiation fails the same way forever: webapp did so every hour for a
// month. --refetch skips negotiation and downloads the refs' objects whole,
// which is expensive, so it is tried at most once per refetchEvery per clone.
func (c config) fetchRefs(repo, remote string, refspecs []string) string {
	why := c.fetchOnce(repo, remote, refspecs, false)
	if why == "" || !brokenPack(why) {
		return why
	}
	marker := filepath.Join(commonDir(repo), refetchFile)
	if info, err := os.Stat(marker); err == nil && c.now.Sub(info.ModTime()) < refetchEvery {
		return why + " (refetch tried " + info.ModTime().Format("2006-01-02") + ")"
	}
	if err := os.WriteFile(marker, nil, 0o644); err == nil {
		_ = os.Chtimes(marker, c.now, c.now)
	}
	if again := c.fetchOnce(repo, remote, refspecs, true); again != "" {
		return "refetch: " + again
	}
	return ""
}

func (c config) fetchOnce(repo, remote string, refspecs []string, refetch bool) string {
	timeout := c.timeout
	args := []string{"-C", repo, "fetch", "--no-tags", "--quiet", "--no-write-fetch-head"}
	if refetch {
		args = append(args, "--refetch")
		timeout *= 10 // a whole history, not an increment
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_, err := exec.CommandContext(ctx, "git", append(append(args, remote), refspecs...)...).Output()
	if err == nil {
		return ""
	}
	if ctx.Err() != nil {
		return "timed out after " + timeout.String()
	}
	return complaint(err)
}

func brokenPack(why string) bool {
	for _, s := range []string{"unresolved delta", "index-pack", "did not send all necessary objects", "bad object", "missing blob"} {
		if strings.Contains(why, s) {
			return true
		}
	}
	return false
}

// complaint is the most useful line git wrote to stderr: the first "fatal:"
// or "error:" line, else the first line, else the exit status.
func complaint(err error) string {
	ee, ok := err.(*exec.ExitError)
	if !ok {
		return err.Error()
	}
	lines := strings.Split(strings.TrimSpace(string(ee.Stderr)), "\n")
	for _, l := range lines {
		if strings.HasPrefix(l, "fatal: ") || strings.HasPrefix(l, "error: ") || strings.HasPrefix(l, "ERROR: ") {
			return strings.TrimSpace(l)
		}
	}
	if lines[0] != "" {
		return strings.TrimSpace(lines[0])
	}
	return err.Error()
}

// removeStaleTmp deletes the tmp_* files a dying index-pack leaves in the
// pack directory. git never cleans them up outside gc, and webapp collected
// 2079 of them, 15G, one per failed hourly fetch. Only files older than
// tmpStaleAfter go: no fetch here runs that long, so one in progress - ours or
// anyone's - is never touched.
func (c config) removeStaleTmp(repo string) {
	dir := filepath.Join(commonDir(repo), "objects", "pack")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "tmp_") || e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil && c.now.Sub(info.ModTime()) > tmpStaleAfter && !c.dryRun {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func commonDir(repo string) string {
	return git(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
}

func (c config) markChecked(commonDir string) {
	p := filepath.Join(commonDir, checkedFile)
	if err := os.WriteFile(p, nil, 0o644); err == nil {
		_ = os.Chtimes(p, c.now, c.now)
	}
}
