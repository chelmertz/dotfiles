//! The built binary, end to end: flags, defaults wired by main.rs, output
//! and exit codes. No socket, proxy or model is reached.

use std::fs;
use std::path::{Path, PathBuf};
use std::process::{Command, Output};

struct Dir(PathBuf);
impl Dir {
    fn new(name: &str) -> Dir {
        let d = std::env::temp_dir().join(format!("wiki-cli-{name}-{}", std::process::id()));
        let _ = fs::remove_dir_all(&d);
        fs::create_dir_all(&d).unwrap();
        Dir(d)
    }
}
impl Drop for Dir {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
    }
}

fn wiki(cwd: &Path, args: &[&str]) -> Output {
    Command::new(env!("CARGO_BIN_EXE_wiki")).current_dir(cwd).args(args).env("HOME", cwd).output().unwrap()
}

fn text(o: &Output) -> (String, String) {
    (String::from_utf8_lossy(&o.stdout).into(), String::from_utf8_lossy(&o.stderr).into())
}

fn write(p: &Path, s: &str) {
    fs::create_dir_all(p.parent().unwrap()).unwrap();
    fs::write(p, s).unwrap();
}

#[test]
fn unknown_command_prints_usage() {
    let d = Dir::new("unknown");
    let o = wiki(&d.0, &["frobnicate"]);
    assert!(!o.status.success());
    assert!(text(&o).1.contains("usage: wiki"), "{:?}", text(&o));
}

#[test]
fn usage_reports_rows_and_refuses_a_bad_date() {
    let d = Dir::new("usage");
    let w = d.0.join("wiki");
    write(&w.join("meta/usage/personal.jsonl"), concat!(
        r#"{"run":"r1","command":"ingest","org":"personal","source":"p/x","start":"1795000000","end":"1795000100","outcome":"ok","pages":1,"usage":{"run":"r1","org":"personal","command":"ingest","requests":1,"input_tokens":1,"cache_write_tokens":0,"cache_read_tokens":0,"output_tokens":9,"charged_tokens":10,"unsettled_requests":0}}"#,
        "\n"
    ));
    let o = wiki(&d.0, &["usage", "--wiki", w.to_str().unwrap()]);
    let (out, err) = text(&o);
    assert!(o.status.success(), "{err}");
    assert!(out.contains("by org") && out.contains("personal") && out.contains("10 tokens"), "{out}");
    // HOME/sync/wiki is the default.
    fs::create_dir_all(d.0.join("sync")).unwrap();
    fs::rename(&w, d.0.join("sync/wiki")).unwrap();
    assert!(text(&wiki(&d.0, &["usage"])).0.contains("personal"));
    let o = wiki(&d.0, &["usage", "--since", "2026-13-01"]);
    assert!(!o.status.success() && text(&o).1.contains("not a date"), "{:?}", text(&o));
}

#[test]
fn lint_exits_non_zero_on_findings_only() {
    let d = Dir::new("lint");
    let w = d.0.join("wiki");
    let p = d.0.join("p");
    fs::create_dir_all(&p).unwrap();
    write(&w.join("pages/personal/a.md"), "fact (source: x). See [b](b.md).\n");
    write(&w.join("pages/personal/b.md"), "fact (source: x). See [a](a.md).\n");
    let args = |w: &Path| vec!["lint".to_string(), "--wiki".into(), w.to_str().unwrap().into(), "--p-root".into(), p.to_str().unwrap().into()];
    let o = Command::new(env!("CARGO_BIN_EXE_wiki")).current_dir(&d.0).args(args(&w)).output().unwrap();
    assert!(o.status.success(), "{:?}", text(&o));
    assert!(text(&o).0.contains("== personal\n  no findings"), "{:?}", text(&o));
    write(&w.join("pages/personal/b.md"), "fact (source: x). See [gone](gone.md) and [a](a.md).\n");
    let o = Command::new(env!("CARGO_BIN_EXE_wiki")).current_dir(&d.0).args(args(&w)).output().unwrap();
    assert!(!o.status.success());
    assert!(text(&o).0.contains("broken link   b.md -> gone.md"), "{:?}", text(&o));
}

#[test]
fn query_gives_vault_notes_to_every_project() {
    let d = Dir::new("query");
    let w = d.0.join("wiki");
    let v = d.0.join("vault");
    let p = d.0.join("p");
    write(&w.join("pages/personal/courts.md"), "# Courts\ncourt pricing is per hour (source: x)\n");
    write(&w.join("pages/eversports/pricing.md"), "# Pricing\ncourt pricing moved to the venue (source: y)\n");
    write(&v.join("slack.md"), "- court pricing question from a colleague\n");
    fs::create_dir_all(p.join("m/booking")).unwrap();
    fs::create_dir_all(p.join("personal/notes")).unwrap();
    let ask = |cwd: &Path| {
        let o = wiki(cwd, &["query", "--wiki", w.to_str().unwrap(), "--vault", v.to_str().unwrap(), "--p-root", p.to_str().unwrap(), "--state", d.0.join("state").to_str().unwrap(), "court", "pricing"]);
        assert!(o.status.success(), "{:?}", text(&o));
        text(&o).0
    };
    let work = ask(&p.join("m/booking"));
    assert!(work.contains("eversports/pricing.md") && work.contains("personal/courts.md"), "{work}");
    assert!(work.contains("vault notes") && work.contains("> - court pricing question"), "{work}");
    let personal = ask(&p.join("personal/notes"));
    assert!(personal.contains("personal/courts.md") && !personal.contains("eversports/pricing.md"), "{personal}");
    assert!(personal.contains("vault notes") && personal.contains("> - court pricing question"), "{personal}");
    let o = wiki(&d.0, &["query"]);
    assert!(!o.status.success() && text(&o).1.contains("usage: wiki query"));
    let o = wiki(&p.join("personal/notes"), &["query", "--wiki", w.to_str().unwrap(), "--vault", v.to_str().unwrap(), "--p-root", p.to_str().unwrap(), "--state", d.0.join("state").to_str().unwrap(), "zebra", "migration"]);
    assert!(o.status.success() && text(&o).1.is_empty(), "{:?}", text(&o));

    // Every query above is in the log, and `wiki usage` reads it back.
    let log = fs::read_to_string(d.0.join("state/queries.jsonl")).unwrap();
    assert_eq!(log.lines().count(), 3, "{log}");
    assert!(log.lines().next().unwrap().contains(r#""project":"m/booking","words":"court pricing","pages":2,"vault":1"#), "{log}");
    let o = wiki(&d.0, &["usage", "--wiki", w.to_str().unwrap(), "--state", d.0.join("state").to_str().unwrap()]);
    let out = text(&o).0;
    assert!(o.status.success(), "{out}");
    assert!(out.contains("  all                              3 queries     1 found no page\n"), "{out}");
    assert!(out.contains(r#"1x  last "#) && out.contains(r#""zebra migration"  (personal/notes)"#), "{out}");

    // A log that cannot be written is reported, and the answer still printed.
    fs::write(d.0.join("blocked"), "").unwrap();
    let o = wiki(&p.join("personal/notes"), &["query", "--wiki", w.to_str().unwrap(), "--vault", v.to_str().unwrap(), "--p-root", p.to_str().unwrap(), "--state", d.0.join("blocked/state").to_str().unwrap(), "court"]);
    let (out, err) = text(&o);
    assert!(o.status.success() && out.contains("personal/courts.md") && err.contains("wiki: query not logged:"), "{out}\n{err}");
}

#[test]
fn start_runs_only_jail_check_and_refuses_bad_values_before_connecting() {
    let d = Dir::new("start");
    let prompt = d.0.join("prompt.md");
    write(&prompt, "x");
    let sock = d.0.join("no-such.sock");
    let start = |run: &str, org: &str, cmd: &str| {
        let o = wiki(&d.0, &["start", "--run", run, "--org", org, "--command", cmd, "--prompt", prompt.to_str().unwrap(), "--socket", sock.to_str().unwrap()]);
        assert!(!o.status.success());
        text(&o).1
    };
    let e = start("r1", "personal", "ingest");
    assert!(e.contains("runs only jail-check"), "{e}");
    assert!(start("r1", "acme", "jail-check").contains("bad org"));
    assert!(start("R-1", "personal", "jail-check").contains("bad run id"));
    assert!(start("r1", "personal", "jail-chek").contains("bad command"));
    // Valid values get as far as the socket.
    assert!(start("r1", "personal", "jail-check").contains("no-such.sock"));
}

#[test]
fn ingest_refuses_an_unknown_org() {
    let d = Dir::new("ingest");
    let o = wiki(&d.0, &["ingest", "--org", "work", "--source", d.0.to_str().unwrap()]);
    assert!(!o.status.success() && text(&o).1.contains("bad org \"work\""), "{:?}", text(&o));
}
