"""obsidian-poll: git activity per logical day, with fewer git calls, and a
silent run when there is nothing to report.

Usage: obsidian-poll.py <obsidian-poll>
"""
import io
import os
import subprocess
import sys
import tempfile
import time as _time
from contextlib import redirect_stdout
from datetime import datetime, timedelta
from importlib.machinery import SourceFileLoader
from importlib.util import module_from_spec, spec_from_loader
from pathlib import Path

os.environ["TZ"] = "UTC"
_time.tzset()
home = tempfile.mkdtemp()
os.environ["HOME"] = home
for k in ("GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM"):
    os.environ[k] = os.devnull

loader = SourceFileLoader("obsidian_poll", sys.argv[1])
poll = module_from_spec(spec_from_loader("obsidian_poll", loader))
loader.exec_module(poll)
poll.CODE_DIR = Path(home) / "code"


def git(repo, *args, when=None, email=poll.GIT_AUTHOR_EMAIL):
    env = dict(os.environ)
    if when:
        env["GIT_AUTHOR_DATE"] = env["GIT_COMMITTER_DATE"] = when.strftime("%Y-%m-%dT%H:%M:%S")
    subprocess.run(["git", "-C", str(repo), "-c", "user.name=t", "-c", "user.email=" + email, *args],
                   check=True, capture_output=True, env=env)


def repo(name):
    r = poll.CODE_DIR / name
    r.mkdir(parents=True)
    git(r, "init", "-q", "-b", "main")
    return r


today = poll.logical_today()
dates = [today - timedelta(days=i) for i in range(poll.LOOKBACK_DAYS + 1)]
at = lambda d, h: datetime.combine(d, datetime.min.time()) + timedelta(hours=h)

a = repo("active")
git(a, "commit", "-q", "--allow-empty", "-m", "old", when=at(today - timedelta(days=30), 12))
# In date order, as real history is: --after stops walking at the first
# commit older than its limit, in the old query and the new one alike.
git(a, "commit", "-q", "--allow-empty", "-m", "someone else", when=at(dates[3], 12), email="x@y")
git(a, "commit", "-q", "--allow-empty", "-m", "d3", when=at(dates[3], 12))
git(a, "commit", "-q", "--allow-empty", "-m", "d1", when=at(dates[1], 10))
git(a, "commit", "-q", "--allow-empty", "-m", "d1b", when=at(dates[1], 23))
# 03:00 belongs to the logical day before: the 04:00 boundary.
git(a, "commit", "-q", "--allow-empty", "-m", "early", when=at(dates[1], 27))

idle = repo("idle")
git(idle, "commit", "-q", "--allow-empty", "-m", "long ago", when=at(today - timedelta(days=60), 12))
long_ago = at(today - timedelta(days=60), 12).timestamp()
os.utime(idle / ".git" / "logs" / "HEAD", (long_ago, long_ago))


def old_counts(r):
    """The algorithm this replaced: one rev-list per repo per day."""
    out = {}
    for d in dates:
        n = int(subprocess.run(
            ["git", "-C", str(r), "rev-list", "--count",
             f"--after={d}T04:00", f"--before={d + timedelta(days=1)}T04:00",
             f"--author={poll.GIT_AUTHOR_EMAIL}", "--no-merges", "HEAD"],
            capture_output=True, text=True, check=True).stdout.strip())
        if n:
            out[d] = n
    return out


calls = []
real_run = subprocess.run


def counting_run(argv, *a, **kw):
    if argv[0] == "git":
        calls.append(argv)
    return real_run(argv, *a, **kw)


poll.subprocess.run = counting_run
got = poll.fetch_git_activity(dates)
poll.subprocess.run = real_run

new = {d: n for d, rows in got.items() for (name, n, _) in rows if name == "active"}
want = old_counts(a)
assert new == want, f"per-day counts differ from the old rev-list:\n new {new}\n old {want}"
assert want == {dates[1]: 3, dates[3]: 1}, want
assert not any(name == "idle" for rows in got.values() for (name, _, _) in rows)
logs = [c for c in calls if "log" in c]
assert len(logs) == 1 and str(a) in logs[0], f"want one git log, for the active repo only: {logs}"

# A run with nothing to report says nothing.
poll.VAULT = Path(home) / "vault"
poll.CLAUDE_PROJECTS_DIR = Path(home) / "none"
poll.DIARY_LOG = Path(home) / "none.jsonl"
poll.CODE_DIR = Path(home) / "empty"
poll.CODE_DIR.mkdir()
poll.gh_json = lambda args: []
buf = io.StringIO()
with redirect_stdout(buf):
    poll.main()
assert buf.getvalue() == "", f"a run with nothing to report printed:\n{buf.getvalue()}"
print("obsidian-poll: ok")
