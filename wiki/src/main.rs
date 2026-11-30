//! wiki maintains the agent-written wiki. `wiki proxy` is the only path from
//! an ingest agent's jail to Anthropic: it holds the seat token the agent
//! never sees, forwards only message requests, and charges every token to the
//! run's org and command. `wiki starter` is the root, socket-activated way to
//! start one jailed agent run for the user.

mod accounting;
mod ingest;
mod jailcheck;
mod lint;
mod peer;
mod policy;
mod proxy;
mod query;
mod querylog;
mod run;
mod starter;
mod stream;
#[cfg(test)]
mod testutil;
mod usage;
mod worker;

use std::collections::HashMap;
use std::os::fd::FromRawFd;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;

/// Fixed: the proxy never forwards anywhere else, whatever Host the agent names.
pub const UPSTREAM: &str = "https://api.anthropic.com";
/// The address the proxy dials for UPSTREAM; its unit's firewall allows only
/// Anthropic's /23 (anthropicApi in nix/hosts/tau/wiki.nix). jail-check probes
/// the same address.
pub const ANTHROPIC_ADDR: &str = "160.79.104.10:443";

fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let res = match args.first().map(String::as_str) {
        Some("proxy") => run_proxy(&args[1..]),
        Some("starter") => run_starter(&args[1..]),
        Some("start") => run_start(&args[1..]),
        Some("jail-check") => run_jail_check(&args[1..]),
        Some("ingest") => run_ingest(&args[1..]),
        Some("query") => run_query(&args[1..]),
        Some("usage") => run_usage(&args[1..]),
        Some("lint") => run_lint(&args[1..]),
        Some("worker") => run_worker(&args[1..]),
        _ => Err("usage: wiki proxy|starter|start|jail-check|ingest|query|usage|lint|worker [--flag value ...]".into()),
    };
    if let Err(e) = res {
        eprintln!("wiki: {e}");
        std::process::exit(1);
    }
}

/// --name value pairs; every flag must be known.
fn flags(args: &[String], known: &[&str]) -> Result<HashMap<String, String>, String> {
    let mut out = HashMap::new();
    let mut it = args.iter();
    while let Some(k) = it.next() {
        let name = k.strip_prefix("--").ok_or_else(|| format!("unexpected argument {k:?}"))?;
        if !known.contains(&name) {
            return Err(format!("unknown flag --{name}"));
        }
        let v = it.next().ok_or_else(|| format!("--{name} needs a value"))?;
        out.insert(name.to_string(), v.clone());
    }
    Ok(out)
}

/// Reads the seat token from a systemd credential file.
pub fn read_token(path: &Path) -> Result<String, String> {
    let s = std::fs::read_to_string(path).map_err(|e| format!("{}: {e}", path.display()))?;
    let t = s.trim();
    if t.is_empty() || t.contains(char::is_whitespace) {
        return Err(format!("{} does not hold one token", path.display()));
    }
    Ok(t.to_string())
}

/// The socket systemd passed (LISTEN_FDS=1, fd 3), or one bound at path.
fn std_listener(path: Option<&String>) -> Result<std::os::unix::net::UnixListener, String> {
    if let Some(p) = path {
        let _ = std::fs::remove_file(p);
        return std::os::unix::net::UnixListener::bind(p).map_err(|e| format!("{p}: {e}"));
    }
    let pid_ok = std::env::var("LISTEN_PID").ok() == Some(std::process::id().to_string());
    if !pid_ok || std::env::var("LISTEN_FDS").ok().as_deref() != Some("1") {
        return Err("no socket passed by systemd and no --listen".into());
    }
    // SAFETY: systemd passed fd 3 to this process as the listening socket.
    Ok(unsafe { std::os::unix::net::UnixListener::from_raw_fd(3) })
}

fn run_proxy(args: &[String]) -> Result<(), String> {
    let f = flags(args, &["registry", "state", "token", "day-tokens", "run-tokens", "connect", "listen"])?;
    let get = |k: &str, d: &str| f.get(k).cloned().unwrap_or_else(|| d.to_string());
    let token = match f.get("token") {
        Some(t) => PathBuf::from(t),
        None => PathBuf::from(std::env::var("CREDENTIALS_DIRECTORY").map_err(|_| "no --token and no CREDENTIALS_DIRECTORY")?).join("seat-token"),
    };
    read_token(&token)?;
    let day: i64 = get("day-tokens", "2000000").parse().map_err(|_| "--day-tokens")?;
    let run: i64 = get("run-tokens", "1000000").parse().map_err(|_| "--run-tokens")?;
    // Anthropic's API address; the unit's firewall allows only its /23 and no DNS.
    let connect: std::net::SocketAddr = get("connect", ANTHROPIC_ADDR).parse().map_err(|_| "--connect")?;
    let listener = std_listener(f.get("listen"))?;
    listener.set_nonblocking(true).map_err(|e| e.to_string())?;
    raise_nofile();
    let rt = tokio::runtime::Builder::new_current_thread().enable_all().build().map_err(|e| e.to_string())?;
    rt.block_on(async move {
        let p = Arc::new(proxy::Proxy {
            upstream: UPSTREAM.parse().unwrap(),
            token: Box::new(move || read_token(&token)),
            registry: PathBuf::from(get("registry", "/run/wiki/runs")),
            accounts: Arc::new(accounting::Accounts::new(PathBuf::from(get("state", "/var/lib/wiki-proxy")), day, run, Box::new(accounting::local_today))),
            client: proxy::pinned_client(connect),
            peer: Box::new(peer::peer_cgroup),
            response_timeout: Duration::from_secs(60),
        });
        let l = tokio::net::UnixListener::from_std(listener).map_err(|e| e.to_string())?;
        eprintln!("proxy: serving");
        p.serve(l).await.map_err(|e| e.to_string())
    })
}

/// Lifts the soft open-files limit to the hard one, as Go's runtime does, so
/// a burst of connections meets the unit's real limit.
fn raise_nofile() {
    // SAFETY: getrlimit/setrlimit on a zeroed rlimit.
    unsafe {
        let mut r: libc::rlimit = std::mem::zeroed();
        if libc::getrlimit(libc::RLIMIT_NOFILE, &mut r) == 0 && r.rlim_cur < r.rlim_max {
            r.rlim_cur = r.rlim_max;
            libc::setrlimit(libc::RLIMIT_NOFILE, &r);
        }
    }
}

fn run_starter(args: &[String]) -> Result<(), String> {
    let f = flags(args, &["runs", "registry", "results", "user", "systemctl", "listen"])?;
    let get = |k: &str, d: &str| f.get(k).cloned().unwrap_or_else(|| d.to_string());
    // SAFETY: geteuid has no preconditions.
    if unsafe { libc::geteuid() } != 0 {
        return Err("starter: must run as root".into());
    }
    let user = f.get("user").ok_or("starter: --user is required")?;
    let uid = uid_of(user)?;
    let s = starter::Starter {
        runs_dir: PathBuf::from(get("runs", "/var/lib/wiki/runs")),
        registry: PathBuf::from(get("registry", "/run/wiki/runs")),
        result_dir: PathBuf::from(get("results", "/var/lib/private/wiki-agent")),
        uid,
        units: starter::Systemd { systemctl: PathBuf::from(get("systemctl", "systemctl")) },
        read_limit: Duration::from_secs(60),
    };
    s.serve(std_listener(f.get("listen"))?).map_err(|e| e.to_string())
}

/// The uid of a user from /etc/passwd; never 0.
fn uid_of(name: &str) -> Result<u32, String> {
    let passwd = std::fs::read_to_string("/etc/passwd").map_err(|e| e.to_string())?;
    passwd
        .lines()
        .filter_map(|l| {
            let mut f = l.split(':');
            let n = f.next()?;
            let uid = f.nth(1)?.parse::<u32>().ok()?;
            (n == name).then_some(uid)
        })
        .find(|&u| u != 0)
        .ok_or_else(|| format!("starter: no non-root user {name:?}"))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn flags_are_strict() {
        let a = |v: &[&str]| v.iter().map(|s| s.to_string()).collect::<Vec<_>>();
        assert_eq!(flags(&a(&["--user", "ch"]), &["user"]).unwrap()["user"], "ch");
        assert!(flags(&a(&["--uid", "0"]), &["user"]).is_err());
        assert!(flags(&a(&["--user"]), &["user"]).is_err());
        assert!(flags(&a(&["user"]), &["user"]).is_err());
    }

    #[test]
    fn token_file_holds_one_token() {
        let d = testutil::TempDir::new();
        let p = d.path().join("t");
        std::fs::write(&p, "abc\n").unwrap();
        assert_eq!(read_token(&p).unwrap(), "abc");
        std::fs::write(&p, "a b").unwrap();
        assert!(read_token(&p).is_err());
        std::fs::write(&p, "\n").unwrap();
        assert!(read_token(&p).is_err());
    }
}

/// Runs in place of Claude Code inside an agent unit (see wiki/jail-check.sh)
/// and leaves its report as result.json for the starter to return.
fn run_jail_check(args: &[String]) -> Result<(), String> {
    let f = flags(args, &["proxy", "user-home"])?;
    let sock = f.get("proxy").cloned().unwrap_or_else(|| "/run/wiki/proxy.sock".into());
    let user_home = f.get("user-home").ok_or("--user-home is required: the home that must be hidden")?;
    let home = std::env::var("HOME").unwrap_or_default();
    let cwd = std::env::current_dir().map(|p| p.display().to_string()).map_err(|e| e.to_string())?;
    let probe = jailcheck::Probe {
        proxy: sock,
        user_home: user_home.clone(),
        markers: vec![home, cwd.clone(), "/var/tmp".into(), "/dev/shm".into()],
        cwd,
        api: ANTHROPIC_ADDR.parse().unwrap(),
        write_targets: vec!["/etc/wiki-jail-check".into(), "/nix/store/wiki-jail-check".into(), "/var/lib/wiki-jail-check".into()],
    };
    let report = jailcheck::run(&probe);
    for c in &report.checks {
        println!("{} {}: {}", if c.pass { "PASS" } else { "FAIL" }, c.name, c.detail);
    }
    std::fs::write("result.json", serde_json::to_vec(&report).unwrap()).map_err(|e| e.to_string())
}

/// Asks the starter for one jail-check run with --prompt and prints the
/// starter's answer as JSON; jail-check.sh is its only caller.
fn run_start(args: &[String]) -> Result<(), String> {
    let f = flags(args, &["run", "org", "command", "prompt", "socket"])?;
    let need = |k: &str| f.get(k).cloned().ok_or_else(|| format!("--{k} is required"));
    // A convenience for the user, not a boundary: the starter socket takes
    // ingest requests from the same uid, which is how `wiki ingest` works.
    // What keeps runs metered is that only `wiki ingest` is meant to ask.
    let command: run::Command = need("command")?.parse()?;
    if command != run::Command::JailCheck {
        return Err(format!("wiki start runs only jail-check; {command} runs go through `wiki {command}`"));
    }
    let req = starter::StartRequest {
        run: run::RunId::try_from(need("run")?)?,
        org: need("org")?.parse()?,
        command,
        prompt: std::fs::read_to_string(need("prompt")?).map_err(|e| format!("--prompt: {e}"))?,
        files: Default::default(),
    };
    let sock = f.get("socket").cloned().unwrap_or_else(|| "/run/wiki/starter.sock".into());
    let resp = starter::ask(Path::new(&sock), &req).map_err(|e| format!("{sock}: {e}"))?;
    println!("{}", serde_json::to_string(&resp).unwrap());
    if resp.ok { Ok(()) } else { Err(resp.error) }
}

/// --wiki, or ~/sync/wiki: the one place every command finds the wiki.
fn wiki_dir(f: &HashMap<String, String>) -> Result<PathBuf, String> {
    match f.get("wiki") {
        Some(w) => Ok(PathBuf::from(w)),
        None => Ok(PathBuf::from(std::env::var("HOME").map_err(|_| "no HOME")?).join("sync/wiki")),
    }
}

/// Health check of the pages a session here may read (its project's org plus
/// personal, as for query); exits non-zero when anything is found.
/// `wiki lint [--wiki DIR] [--p-root DIR]`. Reports only; nothing is rewritten.
fn run_lint(args: &[String]) -> Result<(), String> {
    let f = flags(args, &["wiki", "p-root"])?;
    let wiki = wiki_dir(&f)?;
    let home = std::env::var("HOME").map_err(|_| "no HOME")?;
    let p_root = PathBuf::from(f.get("p-root").cloned().unwrap_or(format!("{home}/p")));
    let cwd = std::env::current_dir().map_err(|e| e.to_string())?;
    let mut found = 0;
    for org in query::orgs_for(&p_root, &cwd) {
        let r = lint::lint_org(&wiki.join("pages").join(org.as_str()));
        if !r.is_empty() {
            found += 1;
        }
        print!("{}", lint::render(org.as_str(), &r));
    }
    if found > 0 {
        return Err(format!("findings in {found} org(s)"));
    }
    Ok(())
}

/// Tokens per org, command and week from meta/usage/*.jsonl, then the
/// query log: `wiki usage [--wiki DIR] [--state DIR] [--since YYYY-MM-DD]`.
fn run_usage(args: &[String]) -> Result<(), String> {
    let f = flags(args, &["wiki", "since", "state"])?;
    let wiki = wiki_dir(&f)?;
    let since = f.get("since").map(|s| usage::parse_date(s)).transpose()?;
    let (rows, bad) = usage::load(&wiki.join("meta").join("usage"))?;
    print!("{}", usage::render(&usage::report(&rows, since), bad));
    let (queries, bad) = querylog::load(&state_dir(&f)?.join(QUERY_LOG))?;
    print!("{}", querylog::render(&querylog::report(&queries, since), bad));
    Ok(())
}

/// The query log's name in the state directory.
const QUERY_LOG: &str = "queries.jsonl";

/// --state, or ~/.local/state/wiki.
fn state_dir(f: &HashMap<String, String>) -> Result<PathBuf, String> {
    match f.get("state") {
        Some(s) => Ok(PathBuf::from(s)),
        None => Ok(PathBuf::from(format!("{}/.local/state/wiki", std::env::var("HOME").map_err(|_| "no HOME")?))),
    }
}

/// Searches the pages a session in the current directory may read:
/// `wiki query [--wiki DIR] [--p-root DIR] [--vault DIR] [--state DIR] [--limit N] words...`.
/// Every session also gets vault notes, as a separate group. Each query is
/// logged; a log that cannot be written is reported, never fails the query.
fn run_query(args: &[String]) -> Result<(), String> {
    // Leading --flag value pairs, then the words.
    let mut split = 0;
    while split < args.len() && args[split].starts_with("--") {
        split += 2;
    }
    let split = split.min(args.len());
    let f = flags(&args[..split], &["wiki", "p-root", "limit", "vault", "state"])?;
    let words = args[split..].join(" ");
    if words.trim().is_empty() {
        return Err("usage: wiki query [--wiki DIR] [--vault DIR] [--p-root DIR] [--state DIR] [--limit N] <words...>".into());
    }
    let home = std::env::var("HOME").map_err(|_| "no HOME")?;
    let wiki = wiki_dir(&f)?;
    let p_root = PathBuf::from(f.get("p-root").cloned().unwrap_or(format!("{home}/p")));
    let limit: usize = f.get("limit").map(|v| v.parse().map_err(|_| format!("--limit {v:?}"))).transpose()?.unwrap_or(5);
    let cwd = std::env::current_dir().map_err(|e| e.to_string())?;
    let orgs = query::orgs_for(&p_root, &cwd);
    let vault = PathBuf::from(f.get("vault").cloned().unwrap_or(format!("{home}/sync/notes")));
    let a = query::answer(&wiki, &vault, &orgs, &words, limit)?;
    print!("{}", a.out);
    for s in &a.skipped {
        eprintln!("wiki: vault source left out: {s}");
    }
    let entry = querylog::Entry { t: worker::now_secs(), project: querylog::project_of(&p_root, &cwd), words, pages: a.pages, vault: a.vault };
    if let Err(e) = state_dir(&f).and_then(|s| querylog::append(&s.join(QUERY_LOG), &entry)) {
        eprintln!("wiki: query not logged: {e}");
    }
    Ok(())
}

/// Ingests one ~/p project folder into one org's pages.
fn run_ingest(args: &[String]) -> Result<(), String> {
    let f = flags(args, &["org", "source", "wiki", "state", "usage", "socket", "p-root"])?;
    let ing = ingest_from(&f)?;
    let source = f.get("source").ok_or("--source is required")?;
    let org = f.get("org").map(|o| o.parse::<run::Org>()).transpose()?;
    let sha = ing.project(org, Path::new(source))?;
    println!("{sha}");
    Ok(())
}

/// Ingests the enrolled personal projects whose notes changed, within its own
/// day cap: `wiki worker [--day-tokens N]`. Exit 1 when something needs a look.
fn run_worker(args: &[String]) -> Result<(), String> {
    let f = flags(args, &["wiki", "state", "usage", "socket", "p-root", "day-tokens"])?;
    let ing = ingest_from(&f)?;
    let home = std::env::var("HOME").map_err(|_| "no HOME")?;
    let state = PathBuf::from(f.get("state").cloned().unwrap_or(format!("{home}/.local/state/wiki")));
    let day_tokens: i64 = f.get("day-tokens").map_or(Ok(300_000), |v| v.parse().map_err(|_| format!("--day-tokens {v:?}")))?;
    let w = worker::Worker { ing: &ing, log: state.join("worker.jsonl"), day_tokens, now: worker::now_secs };
    if !w.pass()? {
        std::process::exit(1);
    }
    Ok(())
}

/// The ingest wrapper with its defaults: ~/sync/wiki, ~/.local/state/wiki, ~/p.
fn ingest_from(f: &HashMap<String, String>) -> Result<ingest::Ingest<ingest::SocketRunner>, String> {
    let home = std::env::var("HOME").map_err(|_| "no HOME")?;
    let get = |k: &str, d: String| f.get(k).cloned().unwrap_or(d);
    let wiki = wiki_dir(&f)?;
    let state = PathBuf::from(get("state", format!("{home}/.local/state/wiki")));
    let ing = ingest::Ingest {
        git: ingest::Git { git_dir: state.join("git"), work_tree: wiki.clone() },
        lock: state.join("ingest.lock"),
        p_root: PathBuf::from(get("p-root", format!("{home}/p"))),
        wiki,
        usage_dir: PathBuf::from(get("usage", "/var/lib/wiki-proxy/usage".into())),
        runner: ingest::SocketRunner(PathBuf::from(get("socket", "/run/wiki/starter.sock".into()))),
        now: ingest::now_utc,
        run_id: ingest::new_run_id,
        scan: ingest::gitleaks_scan,
    };
    std::fs::create_dir_all(&ing.wiki).map_err(|e| e.to_string())?;
    Ok(ing)
}
