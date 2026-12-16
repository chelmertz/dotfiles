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
)

// lsRemote is one remote URL's branch tips and default branch, fetched at
// most once per run however many clones share the URL.
type lsRemote struct {
	once  sync.Once
	ok    bool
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
// when any remote it needed could not be asked or fetched from.
func (c config) sync(repo string, rs *remotes) bool {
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
	ok := true
	for remote, branches := range want {
		url, found := gitq(repo, "remote", "get-url", remote)
		if !found {
			continue // a branch tracks a remote that was removed: nothing to ask
		}
		l := rs.get(c, repo, remote, url)
		if !l.ok {
			ok = false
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
		if len(refspecs) > 0 && !c.fetchRefs(repo, remote, refspecs) {
			ok = false
		}
	}
	return ok
}

func (c config) fetchRefs(repo, remote string, refspecs []string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()
	args := append([]string{"-C", repo, "fetch", "--no-tags", "--quiet", "--no-write-fetch-head", remote}, refspecs...)
	return exec.CommandContext(ctx, "git", args...).Run() == nil
}

func (c config) markChecked(commonDir string) {
	p := filepath.Join(commonDir, checkedFile)
	if err := os.WriteFile(p, nil, 0o644); err == nil {
		_ = os.Chtimes(p, c.now, c.now)
	}
}
