# claude-review

One click on a GitHub PR page starts, or resumes, a Claude Code review
session for that PR in your local clone. The agent never loops; the PR page is
the inbox. On a PR in `review_repos` (the repos the unattended runner covers)
a click never opens a window: the round runs in the PR's one background
session under the runner's pinned policy, and a notification says so.

```
claude-review https://github.com/acme/widgets/pull/1234
claude-review claude-review://acme/widgets/1234
claude-review acme/widgets/1234
claude-review --dry-run <pr>     # print the claude command instead of running it
claude-review post <pr> comment|inline|reply|review --body TEXT   # what the session posts with
claude-review threads <pr>       # what is already on the PR, with ids to reply to
claude-review show <pr> <path>   # a file at the PR head
claude-review grep <pr> <text>   # fixed-string search at the PR head
claude-review diff <pr>          # commits and diff since the last round
claude-review lookup actions/<repo> <tag> <path>   # a GitHub-owned action's file at a release tag
claude-review approve <pr> --at SHA   # yours: approve SHA if the PR is open and SHA its head
claude-review slack [--dry-run] <pr>...   # lines to paste when pinging a reviewer
claude-review tick [--dry-run | --reset | --self-check | --session-check]   # the unattended runner
claude-review log <pr>           # yours: the PR's decision log, oldest first
```

An owner or repo that starts with `-` or is only dots is refused in every
form, since GitHub allows neither and argv would read the first as a flag. A
GitHub URL whose path after the PR number has a `.` or `..` segment is
refused too: a browser would resolve it to another page than that PR.

## Goal and non-goals

Make the review flow that works today by hand, in a terminal opened in the
PR's repo, reachable from the PR page in one click and shareable across Linux
and macOS. The agent reads the PR, posts findings signed `--claude`, and later
rounds resume the same session so the context carries over. Human comments and
the author's own Claude mix freely on the PR, which stays the only place
iteration happens.

- **Not a daemon.** Nothing of ours runs in the background. Claude Code's own
  session store is the only persistent state. The unattended runner designed
  below changes this for accepted PRs only, as a timer-run one-shot.
- **Not a babysitter.** Whatever brings you to the PR today (GitHub
  notifications, the GitHub Slack app) is the inbox; the button is on the page
  you land on. With the runner, elly's page becomes that inbox.
- **Not CI review.** The per-repo review workflows and claude-code-action are a
  separate topic. Anthropic's managed Code Review at $15–25 per review is out.

## Shape

```mermaid
flowchart LR
    gh["GitHub PR page<br/><small>userscript button</small>"] -- "claude-review://" --> cli
    term["terminal<br/><small>pasted command</small>"] -- "claude-review &lt;url&gt;" --> cli
    cli["claude-review CLI<br/><small>find clone · uuid5(PR) · read config</small>"] -- "spawns or resumes" --> s["Claude session<br/><small>one per PR, in the clone<br/>window or --bg</small>"]
    s -- "posts comments" --> pr["GitHub PR<br/><small>the only place iteration lives</small>"]
    pr -. "notification, then a human click" .-> gh
```

Every surface ends in the same CLI call. The loop closes through a
notification and a human click, never through the agent.

## Install

Linux and macOS. Needs `go`, an authenticated `gh` and Claude Code.

In this repo, nix builds it (`package.nix`, tests included) and
`nix/home.nix` registers the URL handler and writes the config, so steps 1
and 5 are done by `home-manager switch`. Elsewhere:

1. Build the binary:

   ```sh
   go install .    # from this directory -> $(go env GOPATH)/bin/claude-review
   ```

2. Trust each repo once: run `claude` in your clone and accept the trust
   prompt. Without it the first click fails with "Workspace not trusted".
   A clone of a repo in `review_repos` needs nothing: claude-review trusts it
   before the first background round (see "Running it").

3. Try it from a terminal:

   ```sh
   claude-review https://github.com/acme/<repo>/pull/<n>
   ```

4. Add the button: install `userscript/github-claude-review.user.js` in
   Violentmonkey or Tampermonkey. Every PR page then shows "copy cmd", which
   copies the command from step 3.

5. Optional, Linux: make the "claude review" button open a terminal directly
   by registering the URL scheme. Adjust the `Exec` path to your
   `$(go env GOPATH)/bin`:

   ```ini
   # ~/.local/share/applications/claude-review.desktop
   [Desktop Entry]
   Type=Application
   Name=claude review
   Exec=/home/you/go/bin/claude-review %u
   NoDisplay=true
   MimeType=x-scheme-handler/claude-review;
   ```

   ```sh
   xdg-mime default claude-review.desktop x-scheme-handler/claude-review
   ```

   Firefox needs three things before a click goes straight through:

   - **The scheme marked external.** In `about:config`, add
     `network.protocol-handler.expose.claude-review` as a boolean set to
     `false`. Without it Firefox blocks the click with "unknown protocol" in
     the console and shows no prompt.
   - **A restart after registering the handler.** Firefox reads the desktop
     entries once at startup, so a handler registered while it runs stays
     "unknown protocol" until a full quit and start. Reloading the page is
     not enough.
   - **Both popup checkboxes ticked once.** The first click asks which app to
     use; tick "Always use claude review". Every click asks whether github.com
     may open the link; tick "Always allow github.com to open claude-review
     links", or the prompt comes back on every click.

   On macOS, use "copy cmd" for now. A locally built AppleScript app with a
   URL type should work without signing, but nobody has verified it yet.

Configuration is optional; the defaults ask before posting anything.

## Config

`claude-review/config.json` under the user config directory
(`os.UserConfigDir()`: `~/.config` on Linux or `$XDG_CONFIG_HOME`,
`~/Library/Application Support` on macOS). Every key is optional.

| key | default | note |
|---|---|---|
| `terminal` | per OS | Absent: `ghostty` on Linux, Terminal.app on macOS. A string: that command instead, with `{dir}` and `{script}` placeholders; the script is written under the user cache dir and runs claude then an interactive shell. `false`: no terminal, the session runs detached with `--bg`. One key, so "a custom command but no terminal" cannot be written. |
| `post_without_asking` | `false` | Pre-approves `claude-review post` for this PR, nothing else. Below. |
| `git_repo_roots` | `["~/code"]` | Where to look for a folder named after the repo. Not passed to the session: it reads only the clone. |
| `clone_path` | `<first root>/{repo}` | Where a repository in `review_repos` with no local clone gets cloned (by `gh repo clone`, before its first round), and where the "not cloned" message suggests cloning any other to, with `{owner}` and `{repo}`, e.g. `~/code/github/{owner}/{repo}`. It must end in `{repo}`, at most 3 levels below a root, with no hidden folder, or the next click would not find the clone; anything else is a config error. It never clones into a path that already exists. |
| `review_prompt` | built in | Later rounds reuse it behind a fixed "new round" preface. `{url}`, `{number}`, `{repo}` (owner/repo) and `{remote}` are filled in; pass `-R {repo}` to every `gh pr` command, since the round policy allows only that form. It replaces the built-in prompt whole, including the rule that a deferred fix ("follow-up PR", "out of scope", "fix later") is a finding when it fits in the PR unless the repository's own instructions set a different rule; copy that rule from `deferralRule` in `command.go` to keep it. |

Unknown keys are an error, so a typo cannot silently change the posting
policy.

```json
{
  "terminal": "kitty --directory {dir} {script}",
  "post_without_asking": true,
  "git_repo_roots": ["~/code", "~/work"]
}
```

### What a click does

On a PR in `review_repos` the table below does not apply. The click takes
the PR's lock, records the acceptance, requests your own review on GitHub
(unless you wrote the PR, are already asked, or have reviewed it: a PR you
were only asked about in a DM is otherwise invisible to elly until its round
posts), and then runs the round the way
`tick` does (see "Each tick"): in the PR's one round session, under the
same launch policy as tick's rounds. A notification says "review of <url>
started (first handover)", or for a PR that had rounds before "review of
<url> started: handed over <date of its first round>, <N> rounds, last:
<the note it last showed, cut at 80 characters>", or "<url> is
mid-round; it continues in the background" when a round is still working
there, in which case nothing starts. A window on the round session, a
session saved under other options, a tripped breaker, or a worker that never
appears is reported the same way and starts nothing. The click records its round in the ledger, so the next tick
settles it like its own (a click's round counts toward neither cap).
A click's first act is a `running` row in elly reading "starting (a click
from <source>)", before any GitHub call or launch, so an open elly page shows
the click within a second whichever link it came from. A round already
running keeps its own row. A click that starts no round puts back the row
the "starting" replaced, or keeps the one its outcome wrote (a gate, a
settled round); a crashed click's row lapses after 2 minutes.

Links may end in `?from=<word>`: the GitHub button sends `github`,
Thunderbird `thunderbird`, weechat's Slack hints `slack` and elly's offer
`elly`. The round records it (`click@<time>?from=<word>`), and
`claude-review stats [-days N]` counts started rounds per source, tick's
own as `tick`. Anyone can write the tag; it is never a permission.

Each click that reaches the launch logs one line to the journal with its
source and timings (stages accept, prepare, bootstrap on a first handover,
clear, launch, listed, and the total), so a slow click names its slow stage:
`journalctl --user -t claude-review.desktop -g timing`.
Watching is opt-in: `claude attach <id>`, or the Open-session link in elly.
A PR GitHub reports merged or closed gets no round: the click records no
acceptance, starts nothing and notifies "<url> is merged/closed; no round".
That is only an early exit; the next tick stops any round still running on
a closed PR, whoever started it ("Each tick", step 2).
Questions end the round as in an unattended one, and answering means
clicking again, which attaches.

Everywhere else, `terminal` decides one thing: whether the click opens a terminal window. The
session itself is the same either way and is found by the PR-derived id.
`post_without_asking` is independent of it; all four combinations are
meaningful.

| click | with a terminal | `terminal: false` |
|---|---|---|
| first on this PR | One headless turn creates the session under the PR-derived id (a few seconds, see below), then a new terminal in the clone resumes it with the review prompt. | Same headless turn, then `--bg --resume` with the review prompt. No window. It appears in `claude agents`; `claude attach <id>` opens it when wanted. |
| later, session idle | New terminal; the session resumes with the re-review prompt. | `--bg --resume` with the re-review prompt, detached. |
| later, session still running in the background | The new terminal attaches to it instead of resuming; type the re-review request there. Nothing tracks or focuses the old window. | Nothing is started. A notification names the running session and `claude attach <id>`. |
| later, session still open in another terminal window (or another click's first turn still running) | Nothing is started. A notification names the window's pid; ask for the new round there. | Same. |
| two clicks at once (a double press, the button and a script) | The second finds the first holding the PR's lock and only says so. The first holds it until its window's session is live, so a click a few seconds later sees it open. | Same; the lock is held until `--bg` returns. |
| from a pasted command in a terminal | Runs inline in that terminal; no new window. | Same as a click: detached, prints the id. |

A session counts as open when its id is in `~/.claude/daemon/roster.json`
(background workers) or in a `~/.claude/sessions/<pid>.json` whose pid is
alive with the recorded start time (every other session, `claude -p`
included). The lock is an `flock` on
`<XDG state dir>/claude-review/locks/<uuid5>.lock`, beside the ledger, and
for one release also on the earlier `<user cache dir>/claude-review/<uuid5>.lock`,
so a click and a tick from builds on either side of the move still exclude
each other. The kernel drops it when the click exits, however it exits.
Every per-PR state write and row send checks it holds that PR's lock.

The exact commands (`claude-review --dry-run <pr>` prints them for a PR):

```sh
# first click only: create the session under the PR-derived id. Neither
# `claude --bg` nor an interactive `claude` honours --session-id for the
# transcript (observed on 2.1.283); `claude -p` does, and everything can
# --resume what -p created. One cheap turn, but seconds long, so with a
# terminal it runs inside the new window, chained with && before the resume,
# and the window opens at once.
claude -p --session-id <uuid5> -n "PR: owner/repo#N" --max-turns 1 "<bootstrap prompt>"

# every click, with a terminal. The prompt comes before --allowedTools,
# which takes a list and would swallow a trailing prompt.
claude --resume <uuid5> "<review or re-review prompt>"

# every click, terminal: false. No window, visible in `claude agents`
claude --bg --resume <uuid5> "<review or re-review prompt>"

# a click while a background session is still running, with a terminal
claude attach <uuid5>
```

The first click therefore needs the clone to be a trusted workspace: run
`claude` there once and accept the trust prompt, or the headless turn fails
with "Workspace not trusted": the new window shows that line and drops to a
shell, and with `terminal: false` a notification carries it. The new
terminal window may still open on Claude Code's own safety check (it shows
one whenever the folder's `.claude/settings.local.json` pre-approves
permissions); confirm it and the review prompt is sent.

### Posting policy is a permission, not a sentence

By default the session does all the reading and parks on the first write to
GitHub, waiting for approval. In a window that is the normal permission
prompt; without a terminal the session shows under "Needs input" in
`claude agents` until someone attaches. That holds in Claude Code's default
permission mode. In auto mode the classifier decides instead of prompting,
and may let `claude-review post` through without asking; the deny rules
below still keep every post on that one signed command.

With `post_without_asking` the CLI adds one `--allowedTools` rule, pinned
to the PR, and the session posts and completes:

```
Bash(claude-review post https://github.com/<owner>/<repo>/pull/<n> *)
```

`claude-review post` is this tool's own posting subcommand. It takes the body
only as inline text, calls `gh api` itself, and appends the `--claude`
signature, so every comment is signed on every machine, not only where a
hook enforces it:

```sh
claude-review post <pr> comment --body TEXT
claude-review post <pr> inline  --body TEXT --path FILE --line N [--side RIGHT|LEFT] --at SHA
claude-review post <pr> reply   --body TEXT --to COMMENT_ID   # answer an existing thread
claude-review post <pr> review  --body TEXT --at SHA # always a COMMENT review, on SHA
claude-review post <pr> resolve --thread COMMENT_ID   # resolve a thread this account started
```

`inline` and `reply` add to the account's draft (pending) review, and `review`
submits that draft with the summary as its body, so the author gets one
notification per round instead of one per comment. A draft holding a comment
this tool did not sign is the user's own and is never added to or sent. A
round cut off before its summary is resumed once; cut off again with comments
in the draft, the PR goes to the user, who submits or discards the draft.

`resolve` takes the id of any comment in the thread, as printed by
`claude-review threads`, and resolves that thread only if this account
started it; a thread someone else started is refused, one already resolved
is left alone. A re-round resolves each thread of its own it judges settled
and leaves open any it does not: an open thread of the user's keeps a clean
round from earning an Approve link. It spends one post of the budget per
thread and head commit.

A review posted this way is always a COMMENT: approving or requesting
changes stays a human action, since the command runs without a prompt.
Before posting, the command lists the PR's comments and prints the URL of an
identical one in the same place instead of posting again. GitHub has
answered an inline comment with a 422 after storing it, and the session's
retry left two identical threads; the check makes a retry harmless. "The
same place" is path, side, and line in the `--at` commit for an inline comment and the thread
for a reply. A PR-level comment or review has no place, so only an
identical one from the last 10 minutes counts, and a later round can still
repeat a short summary. An inline comment anchors on `--at`, the full sha
the session reviewed (`git rev-parse FETCH_HEAD`), not on the head at
posting time: a push in between would otherwise put the old line number on
new code. A review attaches to `--at` for the same reason: attached to the
head, a summary of the old commit made a push during the round look reviewed
(seen 2026-11-02).

Every post counts against a budget per PR and head commit, whichever
session makes it: at most 12 new comments, at most 6 summary reviews (one
per round at the default daily cap), and in an existing thread one reply
per comment from the other side. The summary has its own budget because it
is posted last and carries the verdict: sharing the 12 with the comments, a
round with 12 findings lost it (seen 2026-11-03). The round's prompt states
the limit, and a refused comment tells the round to list the rest in its
summary. A hijacked round
multiplies new comments, while replies are bounded by what others wrote;
the largest real rounds by October 2026 made 8 new posts, and 18 replies,
one per thread. Our own replies are signed and never open a slot, so a
round cannot keep answering itself, and an author who replies twice at one
commit gets two answers (a per-thread limit paused such a PR on
2026-11-02). Past the budget the
post is refused before anything is sent. A round that hit it and still
posted its summary ends as handled, the rest of its findings listed in
that summary; one that never got its summary out ends as `stuck`, with the
PR held back until the next click or re-request. The
budget lives in the runner's ledger, which a post opens for the budget
alone (no migration, no write beyond it), and a post that cannot read it is
refused. A post whose body holds the value of a secret-shaped environment
variable (a name with token, key, secret, pass, auth or cred) is refused
too: the shell expands a bare `$NAME` in a command that matches the post
rule, and no permission rule stops it (checked live on 2026-11-02). A launched
session (a round, the fork, a terminal attach) never gets a GitHub token in
its environment: `GH_TOKEN`, `GITHUB_TOKEN`, `GH_ENTERPRISE_TOKEN`,
`GITHUB_ENTERPRISE_TOKEN` and elly's `GITHUB_PAT` are stripped at launch;
claude-review's own `gh` calls keep them.

Every kind of post (comment, inline, reply, review, resolve) is refused on a PR
GitHub reports merged or closed, read from the PR in the same call that
finds the head for the budget, and refused as well when that read fails.
A round still running when its PR merges would otherwise keep posting until
the next tick stops it, up to 5 minutes later ("Each tick", step 2). Such a
refusal is not a budget refusal and holds nothing back.

### Approving is one command, and never the session's

The session never approves. A round that finds nothing says in its summary
which commit it reviewed and ends by printing:

```sh
! claude-review approve https://github.com/<owner>/<repo>/pull/<n> --at <sha>
```

Typed in the session's window, the `!` runs it as your own shell command.
It approves only when `<sha>` is still the PR head, binds the approval to
that commit, and after a push refuses with "click claude review again".
It reads nothing from the PR's comments: the session writes those, so any
marker in them could be planted by a prompt injection. The sha is visible
in the command you run, and a wrong one can at worst approve the current
head, which running the command already chose to do. The session never gets
a way to approve: an approval counts toward branch protection under your
name, and the session reads untrusted PR content. The one exception is
tick's, below, and it is off unless you write a rule.

### Approving automatically

For a stretch you cannot click (illness, leave), an `auto-approve` file
beside `config.json` lets tick approve for you. One rule per line:

```
owner/repo login[,login...] [until=YYYY-MM-DD]
```

`owner/repo` is exact (no `*`), at least one author is required, and
`until` is inclusive in local time. A line tick cannot read fails every
tick rather than approving more. It is a separate file because its names
are usually work names.

A PR a rule covers counts as asked of you until its first round, so rounds
start without a review request. After each pass, tick spends the PR's
Approve token exactly as a click would (same window, mention and dismissal
gates, same head check, same log, with origin `tick`), but only once GitHub
confirms the PR's author and every commit's author are listed and the PR
has no `no-auto-approve` label. The approval's text says no human read the
PR at that commit. Anything held back stays an Approve row and its reason
goes to the journal.

What it costs: a round's clean verdict is the model's judgement, which the
PR's text and comments can steer, and on a repo with code owners your
approval may be the only code-owner review. Anyone who can label the PR can
stop it with `no-auto-approve`; deleting the rule stops it from the next
tick. Approvals already given stay until someone dismisses them.

Every launch, with or without `post_without_asking`, also passes
`--allowedTools` for the read-only `claude-review threads`, `show`, `grep`
and `diff` for the PR, and
`--disallowedTools` for the ways around this command: `gh api`,
`gh pr comment|review|edit|merge|close`, `gh issue comment` and
`claude-review approve`. That
matters in auto mode, where the classifier rather than the allow list
decides, and where a session once answered a thread with a raw `gh api`
POST because the tool had no `reply`. Deny rules hold in every permission
mode. They match the command prefix, so `curl` with a token, or `gh` behind
a wrapper such as `sh -c`, is not covered; the classifier is what stands
in front of those.

Why not pre-approve `gh` directly: Claude Code matches everything before a
`*` literally and the `*` matches any text, so a rule cannot constrain
flags, and `gh` has several that read a file into a body (`--body-file`,
`-F`, `--input`, `-F key=@file`). The posting subcommand has no such flag,
a `$(cat file)` substitution is matched by Claude Code as its own command,
and a review through it is always a COMMENT.

Blast radius of `post_without_asking`, stated plainly: the session reads
untrusted PR content, and anyone who gets you to click a `claude-review://`
link can start it. Claude's own Read and Grep tools need no permission
inside the clone, so a prompt injection can read any file there, a `.env`
included, and post its contents as inline `--body` text, as a comment or a
non-approving review, on that PR under your account. It cannot approve,
request changes. Whether it can reach anything beyond the PR depends on your
own Claude Code settings, which the session inherits: with auto mode and
`Bash(curl *)` or a broad `Bash(gh *)` allowed, the deny rules above leave
`curl`, `gh gist create` and `gh repo clone` open, so what it reads can leave
the machine and other repositories can be fetched. Anything readable in the
clone can end up on the PR either way. Leave it off unless you want that trade; reviewing with the default
(ask) keeps every post behind a prompt you see.

## The local clone

The clone is context, not the subject. The session starts in it so the repo's
own `.claude/` skills, agents and settings load (they load from the cwd, which
is why the parent folder of all repos is not the cwd). It reads only the
clone, and public files of GitHub's own actions (`lookup`): sibling
repositories are not added, so a malicious PR cannot reach them. Cross-repo context may come back once there is usage to judge it by.
It reads CLAUDE.md, skills
and history from the clone, and gets the PR itself from GitHub with
`gh pr view N -R owner/repo`, `gh pr diff N -R owner/repo` and
`git fetch <remote> pull/N/head` followed by
`claude-review show` and `grep`, where `<remote>` is the clone's remote that
points at the PR's repository (`upstream` in a fork-style clone). Two rules
follow.

- **The CLI never runs a git command that writes or touches the network.**
  Finding the clone is reading remotes. No fetch, no checkout, and never a
  clone: a click must not create a repository on disk.
- **The review prompt forbids changing the working tree.** No checkout, no
  branch switch, no stash, no edits. The clone may be someone's live work,
  including the author's own writer session on the same PR.

| situation | what happens |
|---|---|
| no checkout named `<repo>` under any root, or its remotes do not resolve to owner/repo | In `review_repos`: clone it to `clone_path` and go on; a failed clone is the round's error, retried next tick. Elsewhere: exit with "not cloned", the `clone_path` it expected and `gh repo clone <owner/repo> <clone_path>` (gh picks https or ssh), then click again; a new clone still needs trusting once (install step 2). On Linux a short notification whose one action, run by dunst's middle click, copies that command with `xclip`; on macOS the command is in the notification; from a terminal it is on stderr. |
| several directories match | Shortest path wins, alphabetical among equals. Only checkouts (a `.git` entry) with the exact folder name are candidates, so a `webapp-old` next to `webapp` is never picked. A same-named folder that is not a checkout is searched through, so `~/code/github/grafana/grafana` is found. |
| a folder inside another clone is named `<repo>` | Never a candidate: the search does not enter a checkout. A cloned tree can hold a folder shaped like a bare repository (`HEAD`, `config`, `objects/`, `refs/` committed as files) whose config names any remote and runs commands through `core.sshCommand`; git also gets `safe.bareRepository=explicit`. |
| clone is on another branch, dirty, or behind | Irrelevant. Nothing is checked out; the session fetches the PR head into `FETCH_HEAD` and reads from there. A stale clone only makes `git log` context older. |
| the matched directory is a `git worktree` checkout rather than a main clone | No difference for finding it: detection reads remotes, which works for both. |
| the directory a session started in was removed | The next click re-finds the repo by folder name and resumes there. `claude --resume <id>` searches every project on the machine. The transcript is never lost; the directory only decided where it was filed. |
| remote is not named `origin` | Any remote whose URL resolves to owner/repo counts, and the prompt fetches the PR ref from that remote by name, so a fork-style clone (`origin` = your fork, `upstream` = the repo) works. |
| reviewing your own PR while a writer session has the clone open | Two sessions in the same directory with different ids. Fine, because neither the CLI nor the reviewer writes to the tree. |
| `gh` is not authenticated | The session's first `gh` call fails and says so. The CLI does not pre-check; it would only duplicate the error. |

### Why read-only

Three ways to give the session the PR's code were on the table.

- **Read-only in the existing clone (chosen).** The session fetches the PR ref
  and reads it with `claude-review show` and `gh pr diff`. The developer's checkout is
  untouched. Cost: the reviewer cannot run the PR's tests or build.
- **A worktree per review.** Claude Code's `--worktree` flag gives the session
  its own checkout of the PR head, so tests can run. Cost: a directory per PR
  that we create and nobody removes, and a session whose home directory is that
  disposable worktree. Remove it and every later round resumes somewhere else
  than where its history happened.
- **A throwaway clone per review.** Full isolation, but a clone of a private
  repo on every click, which the rule above forbids.

## Sessions

- **parallel reviews**: independent sessions, one per PR. With a terminal
  that is one window each. `claude agents` lists them grouped by state;
  `a:PR:` filters on the name prefix.
- **re-review**: same command every time. A finished session resumes with the
  prompt, which points it at `claude-review threads` and tells it to reply in
  existing threads (every thread the author replied in gets its answer
  there, settled or not, not only in the summary, and every thread of its own it judges settled gets resolved), never to repeat a finding already on the PR, and to post
  nothing when there are no new commits or replies. Outside `review_repos` a running background one is attached instead, and one open in a window is left alone; in `review_repos` an idle worker is stopped and relaunched, and a working one is left to finish. "Re-review" means a
  transcript exists, so if the first click's bootstrap succeeded but the
  review never started (window closed mid-way, `--bg` failed), the next click carries the re-review preface
  although no review ran yet; the model copes with the missing round.
- **listing**: shared with every other session on the machine. No
  namespaces; the `PR:` name prefix is the separation.
- **`CLAUDE_CONFIG_DIR`**: if you move Claude Code's store, export the
  variable in your session or login environment, not only in a shell rc
  file. The CLI checks the store from its own environment, and a URL
  handler does not read rc files, so it would look in `~/.claude` and treat
  every click as a first one.
- **persistence**: Claude Code's own store. Transcripts under
  `~/.claude/projects/` age out after 30 days unused (`cleanupPeriodDays`);
  background sessions survive sleep and resume after a reboot.
- **own PRs**: reviewing your own PR in a separate session needs nothing
  extra. The writer session picks the comments up on the PR, as today. Only
  a click runs a round there (tick never does), and a clean round ends
  handled with no Approve link: GitHub lets no author approve their own PR.

```mermaid
stateDiagram-v2
    direction LR
    [*] --> running : click (--session-id)
    running --> idle : done, /exit, window closed
    idle --> running : click (--resume with prompt)
    running --> running : click (prompt sent in)
    running --> needs_input : post_without_asking false, or a question
    needs_input --> running : human attaches, answers
    idle --> [*] : 30 days unused, transcript ages out
```

One session per PR, created on the first click and resumed by every later one.
Nothing of ours runs between clicks; "idle" is a file. With a terminal,
nothing runs once the window is closed. With `terminal: false`, finished
sessions also stay listed in `claude agents` until `claude rm <id>`; the
transcript survives that too.

## Pinging a reviewer

`claude-review slack <pr>...` prints one line per PR to paste into Slack,
`- <PR URL>: <a few words>`, and nothing else. A PR that must not go to a
reviewer yet gets no line: its reasons go to stderr and the exit code is 1.

| refused when | read from |
|---|---|
| not open, or a draft | `gh pr view --json state,isDraft` |
| merge conflict, or GitHub has not computed mergeability yet | `mergeable` |
| any check red or pending | `statusCheckRollup`, as `(.conclusion // .state)`: Buildkite rows are commit statuses whose conclusion is always empty |
| an unresolved review thread whose last comment is not the PR author's | `reviewThreads` over `gh api graphql`; the REST comments `threads` prints carry no resolution |

`reviewDecision` is not read: it says whether an approval exists, not whose
turn it is. The words come from one headless `claude -p` turn with no tools (`--tools "" --strict-mcp-config`),
given the commit subjects since the latest review by a person other than
the author (apps excluded by REST `user.type`) and the replies
on that reviewer's threads. With the PR's review session on this machine it
resumes that session (`--resume <uuid5> --no-session-persistence`, so the
turn is not added to the transcript); without one it starts fresh. The CLI
writes the URL itself and rejects a reply that is not one short line or
names a PR as `#N`. The PR text in the prompt is untrusted, so read the
line before pasting it. `--dry-run` runs the gate and prints the claude
command instead.

## Decisions

| | decision | why |
|---|---|---|
| decided | URL scheme, not a localhost server | A server only wins if it removes per-OS setup, and it adds a service unit, CORS and a token instead. |
| decided | No daemon of ours | Claude Code already tracks sessions on both OSes. Nobody wants to maintain launchd units. |
| decided | Agent never loops | Triggers are polling (tokens) or webhooks (hosted infra). The PR is the state; each round is a stateless click. |
| decided | The PR page is the inbox | GitHub notifications and Slack already bring people there; the button waits on the page. |
| decided | Home in the dotfiles repo | Personal tooling: prompt and runner changes ship without review rounds. Moved here from a draft in a work repo on 2026-10-31; a cut-down version can go back to a team later. |
| decided | Repo-specific review knowledge stays in each repo | Launching inside the clone picks up its `.claude/`; this tool carries none of it. |
| decided | Never auto-clone | A click must not create a repository on disk. |
| decided | Headless bootstrap turn on the first click | The only way observed to pin the session id; costs one tiny turn and keeps the tool stateless. |
| open | macOS handler | Unsigned local app launching without a Gatekeeper prompt is believed, not verified. |
| open | Per-session worktree | Would let the reviewer run the PR's tests. Needs a cleanup story first. |
| decided | No `--add-dir`, for now | Claude's file tools read only the clone; reaching another repository takes a shell command, which the runner's launch policy denies. Cross-repo context gets revisited once the tool sees usage. |
| decided | `slack` gates in code, words from Claude | Whether a PR may be sent is a fact gh can answer; only the summary needs a model, and the URL never comes from it. |
| open | Clearing finished background sessions | They stay in `claude agents` until `claude rm`. `tick` stops a merged or closed PR's worker ("Each tick", step 2) but removes nothing. |

## Unattended runner and elly annotations

Design, 2026-10-30, persona-reviewed and revised 2026-10-31, built
2026-10-31. elly's side (escaping, notifications, Host/Origin checks,
annotations) and this tool's `tick`, launch policy and URL verbs follow it.
The timer runs since 2026-11-02, after one round watched by hand.

### Running it

1. List the repos in `review_repos` in the config (`owner/*` or
   `owner/repo`), or one per line in a `review-repos` file beside it, for
   names that should stay out of a shared config. Optional: `daily_cap` (6), `max_running` (3), `total_daily_cap` (24),
   `round_wrapper` (a command prefix such as `["capped"]`), `elly_url`
   (`http://localhost:9876`), `github_user` (asked of gh when empty),
   `auto_start` (false: a review asked of you starts without a first click).
2. Start elly with `-annotation-schemes=claude-review`, so its page renders
   the links.
3. Click claude review on a PR as usual: in a listed repo, that click is the
   acceptance tick needs.
4. `claude-review tick --dry-run` prints what a tick would do and changes
   nothing: no round, no ledger row, no annotation. It also names each owed
   PR it leaves alone because its session is busy or a click holds it, and
   a self-check it would run.
5. `claude-review tick --self-check` runs, by hand, the check every tick
   runs on a new `claude --version` (see "Each tick", step 0) and records
   the version when it passes. It starts throwaway background sessions in
   `~/.local/state/claude-review/self-check`, a git repo of its own that it
   trusts, and stops them again.
6. claude-review trusts a clone for Claude Code before the first background
   round in it (`projects[<clone>].hasTrustDialogAccepted` in
   `~/.claude.json`, the one key written, through a temp file and a rename,
   then read back). `claude --bg` refuses an untrusted folder, and the
   prompt guards the folder's settings and hooks, which rounds never load
   (`--setting-sources ""`). If the write does not hold, nothing starts and
   the error says why.
7. In these dotfiles the `claude-review-tick` timer in `nix/home.nix` runs
   a tick every 5 minutes on weekdays 08:00-22:59 and every 2 hours on the
   even hour otherwise (`nextTick` in `schedule.go` is the same schedule; a
   row lasts until 30 minutes past the next tick, so it never lapses between
   ticks); `systemctl --user start claude-review-tick` runs
   one by hand, and `systemctl --user stop claude-review-tick.timer` pauses
   the timer until the next login. The unit also runs a tick at every login
   (`WantedBy` graphical-session.target), so what was owed while logged out
   starts then.
8. Every real tick reports its health to elly
   (`PUT /api/v0/sources/claude-review/health`; start elly with
   `-health-sources=claude-review`): `ok`, `auth` (the login keyring is
   locked, or GitHub answered a call with 401 or an SSO/SAML 403), `held`
   (the breaker, and nothing else, stopped it), or `failing` (anything else,
   including elly sending no Asked and an empty `review_repos`). elly shows
   anything but `ok` as a banner over its page, `failing` from the second
   run in a row. The note is one of a fixed set of sentences, never an
   error's text. `--dry-run`, `--reset`, `--self-check` and a run that finds
   another tick holding the lock report nothing. Before its first gh call a
   tick asks the keyring whether it is locked (`busctl --auto-start=no`,
   which never starts a daemon) and stops at once if so, rather than hang
   on gh for a minute.
9. Every row carries `stateKey`, the state it was rendered from (as
   `typed` reads it, so a legacy pair keys what it reads as), and elly lights
   it in the state graph it draws in the row's panel. The graph is the states
   page's drawing (`stateGraph` in graph.go, golden
   `testdata/state-graph.json`, regenerated with `-args -update-state-graph`),
   sent once per process before the first row, and a row carries its key only
   once elly took the graph: an elly without the route never sees the field.
   A row a hold or a mention wrote, and the Start offer, carry no key.
10. `claude-review tick --session-check` is the unit's `ExecCondition`. When
   logind says the user has no open session (`closing` or `offline`), it
   reports `paused` to elly and exits 1, which makes systemd skip the run
   (unit-metrics records nothing, so `ReviewTickFailing` stays quiet).
   Anything else, an unreadable answer included, exits 0 and the tick runs.

`testdata/rounds/` holds real rounds as fixtures, recorded read-only and
renamed: `go test -tags record -run TestRecord . -args -record "<pr-url>..."`
records the session's last round as GitHub stood five minutes after its
last post, through a `gh` that refuses everything but reads, and builds no
runner, so it cannot post or start a round. Each fixture's expected outcome
is written by hand from what happened on the PR; `TestRecordedRounds` runs
the real adapter and `tick` over it with every writer faked.

elly becomes the review inbox: claude-review runs rounds unattended and marks
each PR in elly as handled or needing the user, with Approve and Open-session
links, and as running while a round is live.

### Problem

The user gets 5–30 review-request emails a day and relays every claude-review
round by hand. Only the first round on a PR gets a human read of the
description and diff; every later round is a click to re-run, then a
copy-pasted approve command.

An unattended runner removes the relay, but its state (this PR is handled,
this one needs the user) must survive a missed notification, a meeting or a
day offline. elly already owns the place the user looks, its page and the
i3blocks count, so that state goes there.

elly must stay unchanged for anyone who runs no such tool, and must never
learn what Claude is.

### Who owns what

Two tools, one boundary: elly reads GitHub and shows the inbox; claude-review
does everything Claude-shaped, including deciding when a round runs.

| Concern | elly | claude-review |
| --- | --- | --- |
| Poll GitHub, store PR facts | yes | no |
| Score whose turn it is (points) | yes | no |
| Show the inbox: page, i3blocks count | yes | no |
| Send desktop notifications | yes | its own results only: clicks, a failed self-check, every new `needs_you` or `stuck` |
| Store and render annotations, with expiry | yes, generic | no |
| Review one PR in a session (prompts, clone, PR-derived session id) | no | yes, as today |
| Refuse a round while the PR's session is open | no | yes, as today |
| Approve at the reviewed commit (`approve --at`) | no | yes, as today |
| Ledger: acceptance, PR state, rounds, approve tokens | no | new |
| Decide when a round runs, and with which permissions | no | new: `tick` |
| Read a finished round's outcome, checked against GitHub | no | new: `tick` |
| Write annotations to elly | no | new: `tick` |
| Handle clicks on annotation links | no | new: `approve`, `attach`, `fork` verbs on `claude-review://` |
| Write to GitHub | never | yes: reviews, replies, approvals, dismissing the user's own approval |

elly stays read-only toward GitHub. An approval goes out through
`claude-review approve`; elly's next poll sees it, and the next tick drops the
annotation. GitHub holds the approval and the annotation is an expiring cache,
so no state is kept in two places.

claude-review moves from a draft PR in a work repo into this public repo, so
prompt changes and the runner ship without review rounds. The move first
scrubs the work repo's org and repo names from the README, the `go.mod`
module path, the userscript `@namespace` and the test fixtures. Nothing secret
was found in it. A cut-down version can return to the team later.

### Flow

```mermaid
flowchart LR
    gh[GitHub]
    elly["elly<br/>inbox and whose turn"]
    tick["claude-review tick<br/>every 5 min, systemd timer"]
    session["Claude session<br/>one per PR, locked down"]
    user["User<br/>elly page, i3blocks count"]

    gh -- polls every 5 min --> elly
    elly -- PR list, whose turn --> tick
    tick -- annotations, with expiry --> elly
    tick -- start --> session
    session -- reviews, replies --> gh
    gh -- what the round posted --> tick
    tick -- dismiss own approval --> gh
    elly -- inbox, count, notifications --> user
    user -- clicks Approve, Open Claude --> tick
```

Only claude-review writes to GitHub: review comments unattended, approvals
only on the user's click. elly reads GitHub and shows what the user owes.

### claude-review: what it gains

One binary, no daemon: a systemd user timer runs `claude-review tick` every 5
minutes (`OnCalendar=*:0/5`, `Persistent=true`, so a tick missed during
suspend runs on wake), and each tick exits when done.

#### The ledger

A small sqlite file in `~/.local/state/claude-review`, owned by
claude-review alone. It holds:

- **Acceptance**: one row per PR, written by the user's own first
  `claude-review://` click on the PR, with the head and base commit at that
  moment. An existing session file is not acceptance.
- **PR state**: one per accepted PR (`pr_state`), the only source of the
  row elly shows. `transition` in `state.go` is the one place it changes and
  only interprets the `rules` table; `render` is the one writer of a row and
  marks exactly one link Primary on every row that needs the user. Nothing
  reads a row back: the fork verb, for one, gates on the state. A ledger
  from before it is migrated once, by tick, under each PR's lock: each
  accepted PR without a state gets one from its unread round or its stored
  row's exact note, else `idle`. A pass that finds a PR's lock held by a
  click leaves it for the next pass; the first pass that skips none sets a
  flag, and the migration never runs again, so a closed PR, which keeps its
  acceptance, never gets a state back from its old row.
  The daily cap and the breaker are not stored: a PR they hold back shows
  "paused" for that tick only.
- **Bury**: a PR elly reports buried gets no rounds. elly unburies it when
  someone else updates it, a re-request included, and rounds resume. Bury
  replaced the Ignore link (2026-11-16); an old Ignore link says so.
- **Rounds**: each round (PR, head, trigger) is written just before its
  launch, unlisted, with the transcript's size there, and listed once its
  worker shows in Claude Code's roster, in the same step that moves the
  PR; a launch that started nothing takes its row back in the step that
  says so. A crash in between leaves the row unlisted, and the next pass
  settles it first: a listed worker or transcript text past its start
  means it launched, and it is listed and read like any round; neither
  means it never did, and the row goes, so the review is owed again.
  Unlisted rows count toward the caps. Clicks on a PR in `review_repos`
  record theirs too, so tick settles them; those count toward neither cap. Marked read when its result is processed. A
  trigger is one of requested (a request or re-request), replies, answered,
  new head or click, stored as kind, dedupe key (the PR's last update, the
  head, or the click time) and a click's `?from=`. The old text column
  (`click@<time>` and so on) is still written for an older binary, and rows
  with only that text are backfilled on every open but a post's; one no
  parser reads counts toward the caps and tick says so.
- **Claude Code version** the last passing self-check ran on.
- **PR state**: stored as JSON in the old (state, kind, detail) shape and
  read through one converter (`typed.go`) into a variant per state that
  holds only its own data. What the shape can hold but no variant means is
  made safe, never parsed: free text in a launch failure or an unknown pair
  is a launch whose worker may be alive, a drafts count that is not a
  number or an unknown stuck reason is a stop whose reason is unknown.
- **Approve tokens**: one-time, minted by `tick` for one PR at one head.
  No error, log line or elly note carries one: errors never quote a link
  or elly's response body, and notes are fixed words per launch class and
  breaker kind (the stored detail stays in the ledger and tick's output).
  Every token minted before that rule was spent once on upgrade; an
  Approve row gets a fresh one when next shown.
- **Daily round count** per PR.
- **Decision log**: one row per decided event, with the state it moved
  from and to, its effects and the facts it was decided on, and one row per
  approval (the Approve link's token spend and the typed `approve --at`,
  each with the head, where it came from and GitHub's outcome). No column
  holds a token or its hash; free text only as a hash. Tick alone prunes it
  to 90 days. `claude-review log <pr>` prints a PR's rows oldest first, one
  line each, control characters escaped; it opens the ledger read-only and
  refuses to run inside a Claude Code session, rounds and forks included.

#### Each tick

0. Run `claude --version`. On a version the ledger has not recorded, run
   the self-check before anything else: in a scratch repo, start a
   background session with one trivial turn under dontAsk, no settings and
   an allow and a deny list, see its roster entry, its saved options equal
   to those flags and its job state reach `done`, stop it and see its pid
   end, resume it in the background without flags and see the same id
   continue (no fork), stop it. Any mismatch trips the breaker with the reason and sends
   a desktop notification; no round starts until the user resets it, and
   the next tick checks again. A version that cannot be read starts nothing.
1. Read `GET /api/v0/prs` from elly. If elly does not answer, write nothing
   and exit; existing annotations expire on their own. Then read the login
   elly polls as from `GET /api/v0/config/status`: when it has no token, or
   the login is not the one rounds post as (`github_user`, else gh's), exit
   with that reason, since elly's turn reasons are another login's.
2. Stop rounds on closed PRs. For every PR in the ledger that has a live
   worker (under its round session, a round session of an older policy
   version, its window session, or a fork of one) or an unread round, ask
   GitHub whether it is still open. When it reports the PR merged or
   closed, take the PR's lock, `claude stop` each such worker whatever its
   job state (working, `blocked` on a question, idle), wait until its pid
   has ended, and mark the PR's unread rounds read with the annotation
   cleared, as step 8 does for a closed PR. elly no longer lists a closed
   PR, so this step reads the ledger and the roster, not elly. It keeps no
   state and repeats safely, so tick converges on a closed PR from any
   state: a click's round, a merge mid-round, a crash between two writes.
   An unreadable roster, a PR GitHub does not answer for, and a PR a click
   holds are left for a later tick. Claude Code's roster, `sessions/*.json`
   and job files are read entry by entry: an entry that does not parse holds
   only the PRs whose session ids it names (by its roster key or anywhere in
   its bytes), and a roster entry that names no session at all holds every
   PR. A stopped round frees its slot in the
   same tick. A worker on an open PR is never stopped here, a `blocked`
   one included.
3. Pick candidates: the repo is in `review_repos` in claude-review's config
   (`owner/*` for a whole owner, `owner/repo` for one repo), the user did not
   author the PR, it is accepted and not buried in elly, its state lets an
   owed round move it (`stuck` only on a review re-request, never on a push
   alone), and
   it is the user's turn: review requested, re-review requested,
   `ThreadsActionable` above zero, or a new head commit since the last round.
   Changes made by the user's own account trigger nothing, so a round's own
   review cannot start the next round.
4. Skip a PR GitHub reports merged or closed: elly lists it until its next
   poll. A force-push or a new base is a new head like any other: every
   round reviews the whole PR, so nothing waits for a click.
   `testdata/tick-matrix.txt` is what one tick does for every stored state
   and incoming change.
5. Skip a PR the ledger already started a round for at the same head and
   trigger, or at the same head after the PR last changed: a click answering
   a review request covers it, though elly lists the request until its next
   poll. Past the per-PR daily cap, mark it `needs_you` with "paused"
   instead of starting a round. While the breaker is tripped (below), mark
   every owed PR "paused" the same way.
6. Start the round in the PR's round session, at most `max_running` (3) at once, under
   `capped`, and under the launch policy below. Every launcher (a click, a
   tick start or retry, the attach verb) holds the PR's lock, the click's
   `flock`, from reading the session's state until the relaunched worker is
   listed; a PR whose lock a click holds is left for the next tick. Claude
   An owed PR left over once every slot runs gets a `running` row with
   handover, "queued: …", so elly lists it as handed over rather than
   waiting on the user; a later tick starts it. Claude
   Code keeps a background session's options from its first background
   launch, and a later `claude --bg --resume` that passes flags forks the
   session instead of continuing it, live worker or not (2.1.314). So the
   first background launch carries the policy flags and every later round
   none (`claude --bg --resume <id> "<prompt>"`), and only after the
   session's saved options (`respawnFlags` in
   `~/.claude/jobs/<first 8>/state.json`) were read and found equal to the
   current policy; other options, or none readable, start nothing and mark
   the PR `needs_you` with the reason. One difference is repaired instead:
   a user attached to the worker can change its permission mode, and Claude
   Code saves that (`dontAsk` to `plan` on 2026-11-15). When the mode is
   the only difference the reviewer carries on: once the idle worker is
   stopped, claude-review writes the policy back into `respawnFlags` (the
   rest of the job file kept, through a temp file and a rename, then read
   back) and resumes flagless. A flagless resume runs under the saved
   options, not the transcript's last mode (checked live 2026-11-16).
   A session with no transcript yet is
   first created with one headless turn under the policy's permission
   flags. A worker stays alive and idle after its round ends, so:
   - no worker for the session: launch;
   - a worker whose job state is explicitly `done`: read its round first
     (step 8), then `claude stop` it, wait until its pid has ended (the
     roster drops it before the process exits), and launch;
   - any other state, or none, is a round that may still be going: leave
     it. An unreadable roster, or a roster entry naming the PR that does not
     parse, starts nothing either;
   - after the launch, wait until the roster lists a worker for the id; if
     none appears in a minute, mark the PR `needs_you` and record nothing.
     A second worker for the id, or a fork of it, is stopped, the PR marked
     `needs_you`, and the breaker tripped;
   - once the round is recorded, mark the PR `running`, "started by tick"
     (or "tick (retry)", or "a click" for a click's round), with an Attach
     link, and send it to elly at once. It expires `roundLifetime` (2 hours)
     after the launch and is never extended: the longest recorded round
     posted last 82 minutes in, and settling replaces the row long before
     unless ticks stopped. A failed send is logged and the round runs on;
     an elly from before `running` refuses it with a 400 the same way, as
     one from before `stuck` refuses that state, so the nix pin moves elly
     and claude-review together. A PR shows `running` only once its round
     is recorded, and a retry that cannot start shows "nothing started; start it again".
     A launch that may have left a worker alive (launched but never listed,
     or the roster unreadable) offers Open Claude, not Start: no owed review
     and no click launches beside it, and each tick clears it to "nothing
     started" once the roster lists no worker for the PR and no round of it
     is unread; a review that finished meanwhile still settles;
   - a live session for the round session's id that is no worker's (a
     window someone opened on it with `claude --resume`) starts nothing and
     marks the PR `needs_you` "Claude window open; close it to let reviews
     run"; the first tick that sees it gone clears that. A `sessions/` file
     naming the PR that does not parse leaves its window unknown: nothing
     starts that pass and nothing is stored. A pass on which any `sessions/`
     file of a live process does not parse closes no window. Opening the window
     spends the PR's Approve token, so no session that may read prod data
     runs beside a live Approve; the row it restores on close gets a fresh
     one. Windows from
     before clicks went background hold the PR's window session, a
     different id, and no longer hold rounds back.
7. A round whose job is `blocked` (waiting on the user, in practice a
   question its job's `needs` names) gets the question line's row: Open Claude,
   the round's own question when its last message ends on the question line,
   else the job's words, and no
   retry, which would resume on top of the waiting worker. The round stays
   unread, so a worker the user answered in the session shows `running`
   again and is settled when it ends. When the PR's
   head has moved since the round started, a push overtook the question:
   the worker is stopped and the round read, so the new head gets a round
   of its own, which asks again if the question still holds. Left alone,
   the waiting worker held the PR with no round on the new commits. Any
   launch that replaces the question at the same head (a re-request, new
   replies, a click) does the same: the question's round is read and its
   worker stopped before the new one starts. Before, the waiting worker
   made the launch read as busy, so a re-request waited for the answer.
8. For every other round the ledger started and has not marked read, decide the
   outcome from GitHub and the ledger, never from the session's text alone
   (next section). Mark it read.
9. Re-render every PR's row from its state with a fresh expiry, except
   `running`, which keeps its own and is dropped once that has passed. Move
   a state only on positive evidence: the user's own approval stands at the current head,
   or GitHub reports the PR merged or closed. A question row is answered
   when the user replies, after the round settled and without the
   signature, in a review thread holding a signed comment from that round
   (the answer lives on GitHub, where the author sees it too): step 6 then
   owes a round with trigger `answered@<time>`, under the same gates as any
   owed round, so under the daily cap or the breaker the question stays
   and the reply is seen again next tick. elly cannot report this reply,
   since rounds post as the user. Any other post on the PR leaves the
   question; a round that posted no comment can only be answered in the
   session (Open Claude), or dropped by a push. A PR missing from one elly read is
   not evidence; its annotation expires instead.
10. Offer Start on elly's row for a review asked of the user by name (or a
   re-review) in `review_repos` that only a click would start: not accepted,
   not buried, not the user's own, with no state claude-review already holds.
   The offer is an `info` annotation whose one primary link,
   `claude-review://owner/repo/number?from=elly`, elly shows as the row's
   verb. It lives 11 minutes, so it lapses within two ticks once it no longer
   holds, and is skipped while a click holds the PR. A clicked offer is an
   ordinary click: the user's act, as from the mail or the GitHub button.

#### Why a PR got no round

Each tick writes one journal line per PR in `review_repos` that it leaves
alone, "leave <url>: <reason>", and "hold <url>: <note>" for a gate that
needs the user (the daily cap, the breaker). The
reasons: never clicked, buried in elly, nothing owed, a state no owed round
moves, a round already saw this
update, merged or closed since elly's poll, a click holds it, its window or
session is open, a round still runs in its worker, no free slot, or the
needs-you note a failed launch wrote. A started round logs "start a round
on <url>". `journalctl --user -u claude-review-tick -g pull/42` answers
"why did this PR not run". The user's own PRs and repos outside
`review_repos` are never considered and never logged.

#### Mentions of you

elly reports each PR's open @-mentions of you: a comment by an owner,
member or collaborator (not a bot) that names you outside quotes and code,
which you have answered neither by a reply (Claude's signed one counts)
nor by a reaction. It sends URLs, authors and times, never text.

- **A round.** A mention no round has seen yet (written after the PR's last
  round started) is owed, after a request and replies, as `mentioned`; with
  `auto_start` it also accepts the PR. Every round's prompt on a PR in
  `review_repos` names the mentions elly lists as open, by URL, and has
  the round answer those and no others: what the code at the head shows,
  in the thread, signed, with the rest (safety, intent, merge readiness,
  absence, other repos) routed to its question line. With none open the prompt says so; when elly could
  not say, the round answers none and says so in its question line. Which
  comments wait on you is elly's rule alone; claude-review keeps no copy.
- **Your own PRs.** With `auto_start`, a mention no round has seen on a PR
  you wrote starts an `own_mention` round, and nothing else ever does. Its
  prompt answers mentions and reviews nothing, and `post` holds it to that:
  no inline comment, and a review only to send replies already queued in
  the draft. The rule is read from the newest round, so your own click on
  the PR still reviews as before.
- **Approve waits.** While a mention is open, or elly cannot say (an older
  elly, or a PR whose threads it could not all read), the ledger mints and
  honours no Approve token, a token minted before included. The typed
  `claude-review approve --at` is yours and is not gated.
- **The row.** An open mention takes the row of a state that asks nothing
  of you (idle, handled) and of Approve: "adam mentioned you; reply or
  react on GitHub", with Thread as the button. A question, a running round,
  a hold or a stuck state keep their row, and the mention shows once it
  settles. Replying or reacting clears it at elly's next poll. Mentions
  beyond a PR's last five comments, or under a newer reply in their
  thread, are not seen, and a PR untouched for two weeks (elly's icebox)
  has its mentions ignored.

#### The breaker

Every round start and retry goes through one function, and that function
counts. At `total_daily_cap` (24) starts and retries in 24 hours, across all
PRs, it trips: it starts nothing, writes the reason to the ledger, and every
later tick exits non-zero, so the timer's journal shows a failed run. A cap
trip clears itself on the first tick at which fewer than the cap's starts
fall in the last 24 hours, so a loop is still held to the cap per day; a
second cap trip within a week of such a clear latches, with one
notification. A latched trip, a failed self-check and a forked or second
worker wait for `claude-review tick --reset`, which closes it and counts
afresh from that moment. A cap of 0 starts nothing. While it is tripped, clicks on PRs in
`review_repos` start nothing either.

#### Reading a round's outcome

The round's last message carries one of three fixed lines: the approve
line (`claude-review approve <url> --at <sha>`), the question line,
`claude-review: question for the user`, which every prompt asks for when a
round ends on a question only the user can answer, or the nothing line,
`claude-review: nothing to post`, which a later round ends on when there are
no new commits and no reply that needs an answer. None is trusted on its own.
The round's last message is the last assistant text the session wrote after
the round, or its retry, launched: the ledger keeps the transcript's size
at that launch and reads from there, so a round that wrote nothing never
reads as the round before it.

The posted summary opens with a verdict for the author, who sees it with no
approval beside it: "Reviewed at <sha>: nothing found. Recommended for
approval; a human approval follows separately." or "Reviewed at <sha>: N
points to address before approval." An author once read "nothing else is
outstanding" without an approval as unclear.

- **Approve link**: only when the session's approve line names the PR and the
  head `tick` recorded at the round's start, and GitHub shows that the round
  started no new review thread, and none of the user's threads on the PR are
  unresolved. Replies in existing threads do not count: a re-round that only
  confirms fixes ("Settled by <sha>") and resolves those threads is clean. The link is built from the ledger, never
  from the session's text, and carries a one-time token. The row shows the
  round summary and how much changed since the user's last approval. No
  confirmation dialog. An approve line conditioned on CI ("approve once
  green") counts as approve: a red build is the author's to fix. `tick`
  also sends a desktop notification, "<url> needs you: LGTM at <sha>;
  approve it if you agree": approving stays the user's click on the link,
  which elly shows as the row's Approve button.
- **Question line**: `needs_you` with an Open Claude link. It opens
  the session (attach), or a fork of the round once its worker is gone,
  and is the row's Primary link, which elly makes its
  button under that link's label. The note
  carries the question: "Claude has a question for you: <text>", where
  the text is the last paragraph before the question line, on one line,
  control characters dropped, cut at 260 characters with "…". It is the
  session's text and may echo the PR, so elly and the desktop notification
  show it escaped. A message with nothing before the line keeps the bare
  note.
- **Nothing line**, and GitHub shows nothing posted: `handled`. Without the
  line such a round would read as a failed one and be retried; replays of
  past rounds found two of 33 ending this way.
- **Findings after the user's approval**: when the round started new review
  threads at the current head while the user's approval stands at an earlier
  commit and was given before the round started, `tick` dismisses that
  approval, with a message ending `--claude`, and marks the PR `needs_you`.
  An approval given after the round started was given with its findings in
  view, and stays. Any new finding counts, a reply in an existing thread
  does not; severity is not judged. A steered round can therefore block a merge, never let one through.
  This needs write access and no dismissal restriction on the repo.
  The dismissal is a ledger record, written before it is sent (the PR's
  Approve tokens are spent with it) and settled only when a later tick reads
  the review back as dismissed by the user. Until then every tick retries it,
  closed PRs included; a refusal is notified once and the row reads
  "dismissing your approval, retrying". No Approve is offered, minted or
  accepted (link or typed `approve`) while one is pending. It is dropped,
  with one notification, only when the PR reads back as merged or its
  repository as archived; a 404 or 403 keeps it.
- **Clean round under a standing approval**: `handled`. Approval survival is a
  per-repo setting that can change, so `tick` reads the user's latest review
  on the PR from GitHub, never the setting and never elly's `ReviewStatus`,
  which is the PR's overall decision and would count another reviewer's
  approval as the user's.
- **`handled` otherwise** needs the round's summary: a review by the user's
  account posted during the round, at any head (a push mid-round puts it on
  a newer one than `tick` recorded). The summary is posted last, so it is
  what says the round finished. It links to the review.
- **Anything else** (a crash, a shutdown mid-round, an expired `gh` token, a
  rate limit, a stalled prompt, neither line printed): retry once, then
  `stuck` with an Open-session link. Inline comments without a summary
  mean the round was cut off while posting: the retry resumes the same
  session, which knows what it posted, and the post budget caps what it can
  add at that commit (one reply per author comment); a second cut-off reads "round stopped twice
  before posting its summary". A suspended laptop needs none of this: the
  round continues on wake-up, and the timer's missed tick runs then.
- **A transcript that cannot be read** (an I/O error, or shorter than at the
  round's launch) leaves the round for the next tick; the third failure in a
  row reads it as `stuck`, "Claude's transcript could not be read", and
  notifies.

`handled` suppresses only the review-owed reasons in elly. A reason outside
the triggers, such as a top-level question from the author, still counts.

#### Launch policy

An unattended round runs with nobody watching, and the PR author picks the
moment by pushing. It must not inherit the user's settings, which today run in
auto mode and allow `Bash(gh *)` and `Bash(curl *)`; the existing deny rules
cover only `gh api`, the `gh pr`/`gh issue` write commands and
`claude-review approve`, so `curl`, `gh gist create` and `gh repo clone` pass.

`tick` owns the launch arguments:

- an explicit permission mode, with no settings file loaded at all
  (`--setting-sources ""`): not the user's, and not the clone's own
  `.claude/settings.local.json` or committed `.claude/settings.json`, whose
  allow rules (one held `Bash(python3:*)`) and hooks would otherwise apply to
  the round (checked live 2026-11-02);
- an allow list scoped to the PR: read and search the clone (`Read`, `Grep`
  and `Glob` all scoped to `./**`; a bare `Grep` or `Glob` reaches outside it), `gh pr view` and
  `gh pr diff` for that PR, named with `-R owner/repo` (gh reads a bare
  number against the clone's default repository, another one in a fork-style
  clone), `claude-review threads`, `show`, `grep`, `diff`
  and `post` for that PR,
  and `Read` of the session's own spilled tool output
  (`~/.claude/projects/*/<session id>/tool-results/**`), where Claude Code
  puts a large result such as a big diff; checked live on 2026-11-01 to
  refuse another session's;
- instructions appended to the prompt: one command per Bash call (no `;`,
  `&&`, `|`, redirection or `git -C`), the head from `git fetch` and
  `git rev-parse FETCH_HEAD`, and the question line when a refused command
  blocks the round. The first real unattended rounds lost 22 of 61 tool
  calls to exactly these, which no pinned rule matches;
- everything else denied, including reads of secret-shaped paths (`.env`,
  key and credential files), and raw `git show`, `git diff`, `git log` and
  `git grep` by name: Claude Code lets some git reads through without a rule,
  and these four take `--output`, which writes any file, while `git grep -O`
  runs a command. A round reads the PR's code through the subcommands below;
  checked live on 2026-11-02 with a stub on PATH, which saw the reads pinned
  to the PR and none of the raw git, the other PR, an extra `--since`,
  `$(...)`, backticks, `;`, `|` or an environment prefix;
- a test that fails if the launch arguments loosen.

A click on a PR in `review_repos` runs under the same arguments, with the
first-round prompt on its first click. Nobody watches it either.

The first round's persona pass (in `review_prompt`) runs without the skill
machinery: skills from `~/.claude/skills` do not load without a settings
source (2.1.314 answered "Unknown skill: persona-review"). The prompt has
the round read `SKILL.md` and the persona prompts from
`~/.claude/skills/persona-review` and start one reviewer per persona with
`Agent`, and it writes no review file. The policy allows `Agent` and Read
of that one folder. Claude Code checks a Read rule on every hop of a
symlink, and home-manager links each file through its generation's
`home-manager-files` into a store path named after the source, so the rule
is pinned on all three hops (`~/.claude/skills/persona-review/**`,
`//nix/store/*-home-manager-files/.claude/skills/persona-review/**`,
`//nix/store/*-hm_personareview/**`); with any one missing the read was
refused. Checked live 2026-11-02 under these flags: the round read
`SKILL.md` and a persona, a subagent read a persona too and was refused a
`touch`, and a sibling skill's `SKILL.md` was refused.

The policy is one flag set per session, saved by Claude Code at the
session's first background launch and kept for every later round. A
round session is therefore named by the PR and the policy's version
(`policyVersion` in `policy.go`, part of the session id), and any change
to the launch arguments needs a new version: `TestUnattendedArgsArePinned`
fails until the version's pinned fingerprint matches the new flags. **A
policy change starts a fresh session for every PR; the review history up to
then stays in the old session**, which no round resumes again (`claude
--resume <old id>` still opens it by hand). A round running across the bump is settled under
the session it started in, which the ledger records on the round, so it is
not read as ended. Every session from before version 2 has saved, or would be given, older
flags, and is left as it is; version 3 added the persona reads, and version 4 put `-R owner/repo` on
the `gh pr` rules, and version 6 added `lookup`. The window path outside
`review_repos` keeps the PR's own session id.

The posting-policy section above states what a round can reach under the
user's own settings today.

Rounds continue the PR's one session, accepting that an instruction planted in
an earlier commit or reply stays in the transcript after the author removes
it. The launch policy and the GitHub checks on Approve bound what it can do:
bad comments or a blocked merge, never an approval.

#### Reading the PR's code

`claude-review show <pr> <path>`, `grep <pr> <text>` and `diff <pr>` run git
themselves, so the session supplies at most one operand that never reaches
git as a flag (`grep` passes it after `-e`, as a fixed string; `show` after
`<head>:`). Each reads at the PR's head on GitHub, refuses unless the
working directory is a clone of the PR's repository holding that commit,
ignores the user's global git config (`log.showSignature`,
`grep.patternType=perl` and the like would otherwise run on the PR's
content), stops after a minute and cuts its output at 4 MB. `diff` takes
its base from the ledger, never from the session: the head of the newest
round `tick` read on the PR, else the head the user accepted. A base the
session chose could be a stash or an unpushed branch in the user's clone,
and the diff would carry that work into a post. After a rebase the base is
no longer in the PR's history, and `diff` says to use `gh pr diff`.

#### Reading a GitHub action's file

`claude-review lookup actions/<repo> <tag> <path>` prints one file, so that a
point about an action's inputs or defaults needs no person: on 2026-12-23 a
finished round waited hours to be told one default. It reads `actions/*` and
`github/*` only, which are public, so a planted instruction can have it quote
nothing the PR's readers could not open themselves. The ref is always
`refs/tags/<tag>`: a commit pushed to anyone's fork answers under the parent's
name, so a file at a bare sha may be an outsider's. Only rounds are allowed it.
Private repositories, the PR's siblings included, are left out on purpose:
`review_repos` says where a round may post, not whose files it may quote.

#### URL verbs

They extend the path the userscript, Thunderbird and wee already open
(`claude-review://<owner>/<repo>/<n>`), so those keep working unchanged and an
org named like a verb cannot collide.

- `claude-review://<owner>/<repo>/<n>/approve?at=<sha>&token=<t>` runs
  `approve --at` only when the token is one `tick` minted for that PR and sha
  and has not been used; anything else is refused. `approve --at` still
  refuses a head that moved since the review. Without the token, anyone who
  can show the user a link (Slack, a web page) could get unreviewed code
  approved in one click, and the head check would not stop them, because the
  author knows the head.
- `claude-review://<owner>/<repo>/<n>/attach` (Open Claude) opens a
  terminal running `claude attach` on the PR's live background worker,
  under the PR's lock. With no worker, it opens the fork below once a
  review of the PR has ended and its stored state is settled (idle,
  handled, stuck, awaiting{drafts} or
  awaiting{dismissed}) with no live Approve link; held{window} is refused
  as already open, and a running, starting, question or approve state is
  refused until it settles. With no ended review it notifies that Claude
  has not looked at the PR yet. Any other verb is refused. It never resumes the session itself, which would be
  a window under the user's own settings and hold every round back.
- `claude-review://<owner>/<repo>/<n>/fork` (old rows only; Open Claude
  replaced the link) and attach without a worker open a terminal running an
  interactive fork of the round session (`--resume <id> --fork-session
  --session-id <new id>`, the new id recorded in the ledger so tick and a
  later click see the fork's window and hold rounds while it is open),
  so a round's question can be answered with prod data through the
  `metabase-sql` skill. Unattended rounds never get prod access: they read
  text the PR author controls and post without asking, and a read-only key
  plus that channel moves prod rows onto GitHub. The fork is locked so the
  user sees every outbound call: no settings source (the user's own allow
  list pre-approves curl, gh and git push), no MCP servers, default
  permission mode, the round's read rules plus Read on the skill, and
  denies for curl, wget, WebFetch, WebSearch, `git push`, `gh gist`, `op`,
  `printenv`, `env`, an `MB_*` environment prefix, and Write or Edit in the
  clone. `mb-sql` and `claude-review post` are on no list, so each call
  asks with the SQL or the comment body in view. The link is not the gate:
  under the PR's lock the verb opens nothing unless the PR is in
  `review_repos`, its state is a question awaiting the user, and
  the round's job is not working. The fork gets its own session id, so the
  round session and its saved policy are untouched.
- `claude-review://<owner>/<repo>/<n>/ignore` is gone and says so: bury the
  PR in elly instead.

The bare link carries no token, and that is an accepted risk: anyone who gets
the user to open one (a web page past the browser's "open this link?"
prompt, a link in Slack or mail) starts a round on a review_repos PR, enrols
it for unattended rounds, adds the user as a reviewer and lifts a stuck PR.
The worst case is review comments under the user's name, up to the post
caps, until the user buries the PR. It cannot approve (the token above),
merge, or send anything off the machine (the round's tool policy).

The Thunderbird native host passes only `claude-review://[\w.-]+/[\w.-]+/\d+`
(`re.fullmatch` in `nix/thunderbird.nix`), so mail cannot carry a verb. That
pattern stays, and gets a test.

### elly annotations: storage and API

Annotations get their own table, because elly replaces the `prs` table on
every fetch and a column there would be wiped every 5 minutes.

```sql
create table if not exists annotations (
    pr_url     text not null,
    source     text not null,
    state      text not null check (state in ('handled', 'needs_you', 'running', 'stuck')),
    note       text not null default '',
    links      text not null default '[]',
    expires_at text not null,
    primary key (pr_url, source)
);
```

Expired rows are purged on write. A row is never deleted because its PR was
missing from one fetch.

elly's refresh (`StoreRepoPrs`) today deletes every row in `prs` and inserts
the new ones one by one, outside a transaction, so a reader mid-refresh sees a
short list. It moves into one transaction.

```
PUT    /api/v0/prs/{prUrl}/annotations/{source}
       {"state":"needs_you","note":"…","links":[{"label":"…","url":"…"}],"expiresAt":"2026-10-30T14:15:00Z"}
DELETE /api/v0/prs/{prUrl}/annotations/{source}
GET    /api/v0/prs    each row gains Annotations: [...], unexpired only, expiresAt as stored
```

`{prUrl}` is encoded as in the existing bury and golden routes. `source` is
free text to elly; claude-review writes as `claude-review`.

The links claude-review writes:

| Link | When | URL |
| --- | --- | --- |
| Approve | the checks under "Reading a round's outcome" pass | `claude-review://<owner>/<repo>/<n>/approve?at=<sha>&token=<t>` |
| Open Claude | every row; the row's button on a question, a failed review, dismissed approval, unsent drafts, open window, paused. Attaches to the round's worker, or forks the round once no worker holds it | `claude-review://<owner>/<repo>/<n>/attach` |
| Start again | post refused, nothing started | `claude-review://<owner>/<repo>/<n>?from=elly` |
| ? | every row | `claude-review://<owner>/<repo>/<n>/states`: writes the states page (every state and move, drawn from the rules `transition` runs, each state's row text from `render`, this PR's state marked) and opens it in the browser |
| Session | any listed PR a session acted on (source `claude-session`, state `info`) | `claude-resume://<session id>` |

Every tick also reads the transcripts under `~/.claude/projects` (not the
subagent ones) and links each PR in elly's list to the session that last
acted on it: one that opened it (Claude Code's own `pr-link` record) or ran a
`gh` write on it (`gh pr review|comment|edit|merge|close|ready`, or `gh api`
writing to its path). Reads and command output never count, so text other
people wrote cannot choose the session, and claude-review's own round
sessions never count: they keep Attach. The link expires after an hour, so a
transcript Claude Code deletes (`cleanupPeriodDays`, 90 in
`claude/settings.json`) drops off the row. A link to a session with a turn
running carries the note `busy`, which elly shows on the row, and expires
after 15 minutes: it says that the session works, not that it works on this
PR. The `claude-resume://` handler
(`nix/home.nix`) opens the session in its directory, or says it is already
open.

### Validation and rendering

elly rejects anything outside these limits on write, and escapes everything
on render.

| Field | Rule |
| --- | --- |
| `prUrl` | any PR; for one elly does not list yet the row is kept and shows once a poll lists it |
| `source` | 1–40 characters of `[a-z0-9-]` |
| `state` | `handled`, `needs_you`, `running` or `stuck` |
| `note` | at most 300 characters, plain text, no control characters |
| `links` | at most 4, each exactly `{label, url}` |
| `label` | at most 40 characters, plain text |
| `url` | at most 2048 characters; scheme `https` or one named in elly's `-annotation-schemes` flag, empty by default |
| `expiresAt` | RFC 3339, between 1 minute and 24 hours from now; stored as is in `expires_at` and returned unchanged |
| body | at most 4 KiB, unknown fields rejected |

- The page uses `html/template` since elly bde870b, so `note` and `label` are
  escaped. Before that, PR titles rendered raw.
- `html/template` replaces a non-http(s) `href` with `#ZgotmplZ`. An
  allowlisted custom scheme is passed as `template.URL` only after the check
  above, repeated at render time against the current flag, so restarting elly
  without the flag revokes the scheme.
- A custom-scheme link shows its scheme and verb on hover (visible beside
  the label until 2026-11-17, when the user chose a cleaner row): the label
  is the tool's, the hover says what the click runs.
- With no annotations, the page and the count are exactly as today.

### Effect on the count

The i3blocks number becomes the PRs that need the user, so zero is reachable
for review work. elly's scoring of the user's own PRs is unchanged: a stale
or reviewer-less own PR keeps counting until it is closed or shipped.

- `handled`: the PR's review-owed reasons stop counting and it sorts below
  everything on the user; the row stays visible with its note.
- `needs_you`: the PR counts and sorts as on the user even when elly scores it
  0, for example a clean round on a PR elly sees as waiting on the author.
- `running`: like `handled`, the review-owed reasons stop counting: the user
  handed the PR over, and the replies a round is answering do not put it
  back on the user. A row that outlives a dead round hides those reasons
  until it expires, at most `roundLifetime` (2 hours) after the launch.
- `stuck`: counts like `needs_you`, for the outcomes nothing but the user
  moves (a refused post, a round that failed twice); elly marks the row.
- Two sources disagreeing: `needs_you` and `stuck` win.
- An expired annotation is ignored, so a dead runner fails toward showing more
  PRs, never fewer.

### Notifications

elly sends the notifications about PR state. claude-review sends its own
for its clicks' results, a failed self-check, and every `needs_you` or
`stuck` it sets ("<url> needs you: <note>", html-escaped for daemons that
render markup): a question, a clean round with its Approve link,
a paused PR, a window or worker in
the way. One notification per change of state or note, so a gate tick sees
again every five minutes notifies once. `running` never notifies, and it
counts as a change: a round that ends on the same `needs_you` note as the
one before it notifies again.

On each fetch elly compares every PR's point reasons with the previous fetch.
A PR that gains one of the reasons below gets one desktop notification: the PR
title and the new reason in elly's own words. elly's notifier does not read
annotations, so the claude-review row below is sent by tick, not elly.

| Event | Reason elly already computes |
| --- | --- |
| Own PR approved | Own PR is approved, should be a simple merge |
| Comments on own PR, or replies to the user's threads | Someone asked us something, or reacted to our comment (n comments) |
| Changes requested on own PR | Someone wants you to change something |
| Review requested from the user | the reasons for someone else's PR entering the inbox |
| claude-review round needs the user (clean, question, failed, paused, approval dismissed) | the annotation's note |

Only these reasons notify. Score-only reasons (PR size, staleness, who
commented last, drafts) move the count and the sort but never interrupt,
otherwise every comment anywhere would ping.

- Plain text, escaped: the notification daemon renders markup, and a PR title
  or a note must not restyle it (a bold "safe to merge").
- Normal urgency, so it times out: the inbox and the count hold the state, a
  missed notification loses nothing.
- Its default action opens the elly page (middle click in this dunst config; left click only closes).
- Sent once per PR and reason kind, not reason text, so a comment count
  changing in the text does not notify again. The last reason kinds per PR are
  kept in elly's database so a restart does not re-send.
- The first start with `-notify` records a silent baseline. More than three
  notifications from one fetch (say, after a week away) coalesce into one
  summary.
- Off unless elly is started with `-notify`, so a stock elly behaves as today.
- Needs nothing from annotations or Claude, so it can ship first.
- The filtered reasons above apply to owners named in `-work-owners`. A PR
  from any other owner, such as an open-source contribution, notifies on every
  change by someone else: a comment, a review, an approval, a push. elly sees
  each from fields it already stores: `LastUpdated` moving with someone else as
  `LastPrCommenter`, a new `HeadRefOid`, or a changed `ReviewStatus`. Unknown
  owners therefore get the loud default, the safe side for PRs the user must
  act on in person.

### Trust

elly listens on `localhost:9876` with Go's default mux, and today no handler
checks Host or Origin. A web page can POST bury and refresh blind, and one
using DNS rebinding can read the PR list (private repo titles) or replace the
PAT. With annotations it could also hide PRs. elly therefore gains:

- requests whose `Host` is not its listen address are rejected;
- writes with a cross-site `Origin` are rejected;
- annotation writes need a bearer token read from a 0600 file under
  `$XDG_RUNTIME_DIR`.

Worst case for a hostile local process, which can read that file: a PR hidden
from the count for up to 24 hours (the TTL ceiling), or a link with an
allowlisted scheme on the page. An approve link it writes still fails without
a token from claude-review's ledger.

### Open questions

None for the design. Settled: the state is named `needs_you`; a systemd user
unit reaches the notification daemon over the session bus (checked
2026-10-30); approval survival is read per PR; unattended rounds post without
the user reading each one, inside the launch policy; Approve is one click with
a ledger token; `tick` dismisses the user's own approval when a later round
posts findings; rounds continue the PR's one background worker; own-PR scoring stays as it is.

### Policy decisions

These are answers about people and permission, not engineering. Each one
holds until whoever owns it says otherwise; the last column says what changes
in the design when it flips. Settled 2026-10-31.

| Question | Asked of | Answer | If it flips |
| --- | --- | --- | --- |
| Is it OK that the reviewer posts follow-up review comments on colleagues' PRs automatically, signed --claude, without the user reading each one first? | Engineering manager, or whoever owns AI use | Yes | Unattended rounds stop posting; each round's comments wait for the user as a draft, and `needs_you` carries "review the draft" |
| Does the user's approval count as the required review when the user clicks Approve on the reviewer's verdict for a follow-up push, without re-reading the diff? | Engineering manager | Yes | The Approve link opens the diff since the user's last approval instead of approving; the user approves from there |
| Is AI PR review a team deliverable, or personal tooling? | Team lead | Personal; the experiment feeds something more generic later | The tool moves to a team repo, and prompt and runner changes go through review |
| Which repos may get automated review comments? | Each repo's owning team | A per-repo allowlist in the config (`review_repos`); a large shared monorepo is deliberately left out | Add or remove the repo in `review_repos`; nothing else changes |
| Should a new round run on every push to a reviewed PR, or only after a re-review request? | Colleagues reviewed most often | Every push | Drop "new head commit" from the triggers; re-review requests and thread replies still start rounds |
| May one Claude seat run background reviews, a few dozen a day, or does that need a separate budget? | Owner of the Claude licences | The user's seat covers it; the per-PR daily cap is the budget brake, and `total_daily_cap` only stops a runaway | Lower `total_daily_cap` to the budget |
| Is anyone using or waiting on the earlier team-repo draft? | Colleagues | No one had seen it | Nothing; the draft is closed when the code moves |

The policy questions are answered under "Policy decisions" above. elly's
`-work-owners` only decides how loudly an owner notifies; which repos get
rounds is `review_repos`.

## Development

```sh
go test -cover ./...      # 90.6% of statements on 2026-10-31
golangci-lint run ./...
make props-long           # the rapid property tests, 10000 cases each
make mutate               # gremlins, one worker; fails under .gremlins.yaml's thresholds
```

The last two are slow, so `.github/workflows/claude-review-slow-tests.yml`
runs them daily rather than on every push. Every invariant the runner rests
on has a test that was first shown failing with the check removed: the
pinned launch arguments, the one-time approve token, the Thunderbird host's
pattern, the dry run that writes nothing.

`package.nix` runs the tests in every nix build of the home configuration, so
a failing test fails `home-manager switch`.

Verified by hand on Claude Code 2.1.283 (Linux): `-p --session-id` creates
the transcript under the given id; `--bg --session-id` and an interactive
`--session-id` do not; `--bg --resume` on an id without a transcript crashes;
`--resume` into a running background session is refused with an attach hint;
`--bg` in an untrusted directory fails with "Workspace not trusted";
`--disallowedTools "Bash(gh api *)"` blocks `gh api` under
`--permission-mode auto`. On 2.1.310: a window started with
`claude --resume <id>` records `<id>` in `~/.claude/sessions/<pid>.json`, as
does `claude -p --session-id <id>`, and `procStart` there is field 22 of
`/proc/<pid>/stat` (`ps -o lstart=` without a /proc, read from the binary,
not run on a Mac). On 2.1.314: a background session keeps the options of its
first background launch (`respawnFlags` in the job's `state.json`: the
flags without `--bg`, `--resume` and the prompt, `--allowedTools` and
`--disallowedTools` included); `--bg --resume <id>` with any flags on a
session that has run in the background before forks it ("keeps its own
saved options, so the flags you passed started a copy"; the roster's new
worker has `dispatch.launch.fork: true` and `launch.sessionId` `<id>`),
live worker or not, and without flags continues `<id>` in place under the
saved options, which still refuse what they refused (checked with a denied
Read); the first `--bg` launch of a session created with `claude -p`
continues it in place with the flags given; `claude stop` and `claude agents --json` refuse to run without a
terminal (claude-review runs `stop` under `script`); `stop` returns in about
0.6 s while the worker's pid lives on for a moment, and closes any attached
viewer; the job state in `~/.claude/jobs/<first 8>/state.json` stays `done`
after a stop; `--bg --session-id` ignored the given id once more. Not yet verified: whether the deny rule also
catches `command gh api` or `env gh api`, whether a `!` command typed by
the user runs despite the session's deny rules (expected, since those govern
the model's tool calls), whether `--allowedTools` on the resume line blocks sending a prompt
into a running session on 2.1.285 or later, and the macOS handler.
