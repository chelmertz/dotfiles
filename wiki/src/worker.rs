//! `wiki worker`: ingests the personal projects the user enrolled (a
//! `.wiki-auto` file in the project folder, written by p-launcher), at most
//! one paid ingest per change of their notes, within a daily token cap of its
//! own. Every pass leaves a trail in worker.jsonl: run ids before anything is
//! spent, the proxy's full record of each run after it.

use std::fs;
use std::io::Write;
use std::path::PathBuf;

use serde::Deserialize;
use serde_json::{Value, json};

use crate::accounting::Usage;
use crate::ingest::{ITEM_FILES, Ingest, RunOpts, Runner, input_hash, read_item, valid_page_path};
use crate::run::{Org, RunId, Trigger};
use crate::usage::local_day;

/// Its presence in ~/p/personal/<name> enrols the project. p-launcher's
/// `wiki-auto` verb writes and removes it (p-launcher/wiki.go, wikiAutoMarker).
pub const MARKER: &str = ".wiki-auto";
/// Existing pages one unattended result may change.
pub const MAX_REWRITES: usize = 5;
/// Runs per unattended ingest: no retry, so one project spends at most the
/// proxy's per-run cap, and a day at most the worker's cap plus that. A
/// rejected result waits for changed notes or a hand run, which retries.
pub const ATTEMPTS: usize = 1;
/// Refusals about the seat, the budget or the proxy's own state, not about
/// what the agent sent.
const ENVIRONMENTAL: &[&str] = &["budget-day", "budget-run", "token", "state"];

pub struct Worker<'a, R: Runner> {
    pub ing: &'a Ingest<R>,
    /// ~/.local/state/wiki/worker.jsonl
    pub log: PathBuf,
    pub day_tokens: i64,
    pub now: fn() -> i64,
}

/// One line of worker.jsonl as read back; other fields are for people.
#[derive(Deserialize)]
struct Line {
    t: i64,
    kind: String,
    #[serde(default)]
    project: String,
    #[serde(default)]
    input: String,
    #[serde(default)]
    runs: Vec<String>,
}

/// One usage row as the worker needs it.
#[derive(Deserialize)]
struct Row {
    run: String,
    source: String,
    #[serde(default)]
    input: Option<String>,
    #[serde(default)]
    usage: Option<Usage>,
    #[serde(default)]
    usage_error: Option<String>,
}

/// What the proxy's record says a run spent.
enum Spend {
    Nothing,
    Charged(Usage),
    Unknown(String),
}

impl<R: Runner> Worker<'_, R> {
    /// The wrapper's own reading of the record, so both apply the same
    /// checks (run, org and command). No record: the proxy writes its
    /// reservation before forwarding anything, so nothing was spent.
    fn record(&self, run: &str) -> Spend {
        let Ok(id) = RunId::try_from(run.to_string()) else {
            return Spend::Unknown(format!("bad run id {run:?} in the trail"));
        };
        match self.ing.read_usage(&id, Org::Personal) {
            (_, Some(e)) => Spend::Unknown(e),
            (Some(u), None) => Spend::Charged(u),
            (None, None) => Spend::Nothing,
        }
    }

    fn append(&self, v: Value) -> Result<(), String> {
        let line = v.to_string();
        println!("{line}");
        if let Some(d) = self.log.parent() {
            fs::create_dir_all(d).map_err(|e| e.to_string())?;
        }
        let mut f = fs::OpenOptions::new().create(true).append(true).open(&self.log).map_err(|e| format!("{}: {e}", self.log.display()))?;
        writeln!(f, "{line}").and_then(|_| f.sync_data()).map_err(|e| format!("{}: {e}", self.log.display()))
    }

    fn lines(&self) -> Vec<Line> {
        fs::read_to_string(&self.log).unwrap_or_default().lines().filter_map(|l| serde_json::from_str(l).ok()).collect()
    }

    fn rows(&self) -> Vec<Row> {
        let p = self.ing.wiki.join("meta/usage").join(format!("{}.jsonl", Org::Personal));
        fs::read_to_string(p).unwrap_or_default().lines().filter_map(|l| serde_json::from_str(l).ok()).collect()
    }

    /// Whether this input was already paid for, by hand or by the worker,
    /// including a worker run that was killed before it wrote its row.
    fn paid(&self, name: &str, input: &str, starts: &[&Line], rows: &[Row]) -> bool {
        let source = format!("p/{name}");
        let by_row = rows.iter().any(|r| {
            r.source == source && r.input.as_deref() == Some(input) && (r.usage_error.is_some() || r.usage.as_ref().is_some_and(|u| u.charged_tokens > 0))
        });
        by_row
            || starts.iter().filter(|l| l.project == name && l.input == input).flat_map(|l| &l.runs).any(|r| match self.record(r) {
                Spend::Nothing => false,
                Spend::Charged(u) => u.charged_tokens > 0,
                Spend::Unknown(_) => true,
            })
    }

    /// One pass. Ok(true) when nothing needs a look (exit 0).
    pub fn pass(&self) -> Result<bool, String> {
        let t0 = (self.now)();
        let today = local_day(t0).ok_or("no local date")?;
        self.append(json!({"t": t0, "kind": "pass", "day_tokens": self.day_tokens}))?;
        let past = self.lines();
        let starts: Vec<&Line> = past.iter().filter(|l| l.kind == "start").collect();
        let mut clean = true;
        let mut spent = 0;
        let mut stop: Option<String> = None;
        for r in starts.iter().filter(|l| local_day(l.t) == Some(today)).flat_map(|l| &l.runs) {
            match self.record(r) {
                Spend::Nothing => {}
                Spend::Charged(u) => spent += u.charged_tokens,
                Spend::Unknown(e) => stop = Some(format!("spend of run {r} unknown: {e}")),
            }
        }
        let mut counts = std::collections::BTreeMap::<&str, u32>::new();
        let dir = self.ing.p_root.join(Org::Personal.as_str());
        let mut names: Vec<String> = match fs::read_dir(&dir) {
            Ok(rd) => rd.filter_map(Result::ok).map(|e| e.file_name().to_string_lossy().to_string()).collect(),
            Err(e) => return Err(format!("{}: {e}", dir.display())),
        };
        names.sort();
        let mut rows = self.rows();
        for name in names {
            if stop.is_some() {
                break;
            }
            let path = dir.join(&name);
            let Ok(md) = fs::symlink_metadata(&path) else { continue };
            if md.file_type().is_symlink() {
                // Never followed: it may lead into another org's folder.
                self.append(json!({"t": (self.now)(), "kind": "skip", "project": name, "why": "symlink"}))?;
                continue;
            }
            if !md.is_dir() || !fs::symlink_metadata(path.join(MARKER)).is_ok_and(|m| m.is_file()) {
                continue;
            }
            let item = match read_item(&path).and_then(|i| {
                valid_page_path(&format!("{name}.md")).map_err(|_| format!("project name {name:?} is not a lowercase slug"))?;
                Ok(i)
            }) {
                Ok(i) => i,
                Err(e) => {
                    clean = false;
                    self.append(json!({"t": (self.now)(), "kind": "error", "project": name, "why": e}))?;
                    continue;
                }
            };
            if !ITEM_FILES.iter().any(|f| item.contains_key(f)) {
                continue;
            }
            if self.ing.unchanged(Org::Personal, &name, &item) {
                *counts.entry("unchanged").or_default() += 1;
                continue;
            }
            let input = input_hash(&item);
            if self.paid(&name, &input, &starts, &rows) {
                *counts.entry("tried on this input").or_default() += 1;
                continue;
            }
            if spent >= self.day_tokens {
                *counts.entry("not reached: day cap").or_default() += 1;
                continue;
            }
            let ids = (0..ATTEMPTS).map(|_| RunId::try_from((self.ing.run_id)())).collect::<Result<Vec<_>, _>>()?;
            self.append(json!({"t": (self.now)(), "kind": "start", "project": name, "input": input, "runs": ids}))?;
            let opts = RunOpts { trigger: Trigger::Worker, ids: Some(ids.clone()), max_rewrites: Some(MAX_REWRITES) };
            let res = self.ing.project_with(Some(Org::Personal), &path, &opts);

            // The proxy records a refusal just after answering it; by now the
            // wrapper has returned, so the record is complete.
            let mut records = Vec::new();
            let (mut charged, mut unknown, mut policy) = (0, None, Vec::new());
            for r in &ids {
                match self.record(r.as_str()) {
                    Spend::Nothing => records.push(json!({"run": r, "record": null})),
                    Spend::Charged(u) => {
                        charged += u.charged_tokens;
                        policy.extend(u.refusals.keys().filter(|k| !ENVIRONMENTAL.contains(&k.as_str())).cloned());
                        records.push(json!({"run": r, "record": u}));
                    }
                    Spend::Unknown(e) => {
                        records.push(json!({"run": r, "error": e}));
                        unknown = Some(e);
                    }
                }
            }
            spent += charged;
            rows = self.rows();
            let attempted = rows.iter().any(|row| ids.iter().any(|i| i.as_str() == row.run));
            let decision = match (&res, &unknown) {
                (_, Some(e)) => {
                    stop = Some(format!("spend unknown: {e}"));
                    "spend unknown"
                }
                _ if !policy.is_empty() => {
                    stop = Some(format!("the proxy refused the agent: {}", policy.join(", ")));
                    "policy refusal"
                }
                (Ok(_), _) => "ok",
                (Err(_), _) if charged > 0 => "paid failure",
                (Err(_), _) if attempted => {
                    stop = Some("a run failed without spending (starter, seat or budget); next pass retries".into());
                    "failed without charge"
                }
                (Err(_), _) => "error before spending",
            };
            if decision != "ok" {
                clean = false;
            }
            let result = match &res {
                Ok(s) | Err(s) => s.clone(),
            };
            self.append(json!({"t": (self.now)(), "kind": "end", "project": name, "input": input, "decision": decision, "result": result, "charged": charged, "runs": records}))?;
        }
        if stop.is_some() {
            clean = false;
        }
        self.append(json!({"t": (self.now)(), "kind": "pass-end", "spent_today": spent, "day_tokens": self.day_tokens, "skipped": counts, "stopped": stop, "exit": if clean { 0 } else { 1 }}))?;
        Ok(clean)
    }
}

/// Seconds since the epoch.
pub fn now_secs() -> i64 {
    std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).unwrap().as_secs() as i64
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::ingest::Git;
    use crate::starter::{StartRequest, StartResponse};
    use crate::testutil::TempDir;
    use std::cell::{Cell, RefCell};
    use std::io;
    use std::path::Path;
    use std::sync::atomic::{AtomicUsize, Ordering};

    const GOOD: &str = r#"{"pages":[{"path":"tools/backup.md","content":"restic replaces Dropbox since 2026-01-01 because it encrypts client-side ([source](https://example.org/x))."}]}"#;
    /// Noon UTC on 2026-11-29: the same local day in any zone within 11 h.
    const NOON: i64 = 20786 * 86400 + 12 * 3600;

    fn next_id() -> String {
        static N: AtomicUsize = AtomicUsize::new(0);
        format!("w{}", N.fetch_add(1, Ordering::Relaxed))
    }

    /// Answers like the starter and writes the proxy's record of the run.
    struct Fake {
        usage: PathBuf,
        result: RefCell<String>,
        charge: Cell<i64>,
        fail: Cell<bool>,
        refusal: Cell<Option<&'static str>>,
        stray: Option<PathBuf>,
        calls: RefCell<Vec<String>>,
    }

    impl Runner for &Fake {
        fn start(&self, req: &StartRequest) -> io::Result<StartResponse> {
            self.calls.borrow_mut().push(req.run.to_string());
            if let Some(p) = &self.stray {
                fs::write(p, "synced in mid-run").unwrap();
            }
            if self.fail.get() {
                return Err(io::Error::other("socket gone"));
            }
            let refusals = self.refusal.get().map_or(json!({}), |r| json!({r: 1}));
            let rec = json!({"run": req.run, "org": "personal", "command": "ingest", "requests": 1, "input_tokens": 1, "cache_write_tokens": 0,
                "cache_read_tokens": 0, "output_tokens": 1, "charged_tokens": self.charge.get(), "unsettled_requests": 0, "refusals": refusals});
            fs::write(self.usage.join(format!("{}.json", req.run)), rec.to_string()).unwrap();
            let ok = self.refusal.get().is_none();
            Ok(StartResponse { ok, result: self.result.borrow().clone(), unit_result: "success".into(), error: if ok { String::new() } else { "refused".into() } })
        }
    }

    struct Rig {
        d: TempDir,
    }

    impl Rig {
        fn new() -> Rig {
            let d = TempDir::new();
            for p in ["p/personal", "p/m", "wiki", "usage", "state"] {
                fs::create_dir_all(d.path().join(p)).unwrap();
            }
            Rig { d }
        }
        fn path(&self, p: &str) -> PathBuf {
            self.d.path().join(p)
        }
        /// A personal project with notes, enrolled or not.
        fn project(&self, name: &str, enrolled: bool) -> PathBuf {
            let p = self.path("p/personal").join(name);
            fs::create_dir_all(&p).unwrap();
            fs::write(p.join("DECISIONS.md"), format!("## 2026-01-01 {name}\nrestic replaces Dropbox.\n")).unwrap();
            if enrolled {
                fs::write(p.join(MARKER), "").unwrap();
            }
            p
        }
        fn fake(&self) -> Fake {
            Fake {
                usage: self.path("usage"),
                result: RefCell::new(GOOD.into()),
                charge: Cell::new(1000),
                fail: Cell::new(false),
                refusal: Cell::new(None),
                stray: None,
                calls: RefCell::new(Vec::new()),
            }
        }
        fn ingest<'a>(&self, f: &'a Fake) -> Ingest<&'a Fake> {
            Ingest {
                wiki: self.path("wiki"),
                git: Git { git_dir: self.path("state/git"), work_tree: self.path("wiki") },
                lock: self.path("state/ingest.lock"),
                p_root: self.path("p"),
                usage_dir: self.path("usage"),
                runner: f,
                now: || NOON.to_string(),
                run_id: next_id,
                scan: |_| Ok(()),
            }
        }
        fn pass(&self, f: &Fake, cap: i64) -> bool {
            let ing = self.ingest(f);
            Worker { ing: &ing, log: self.path("state/worker.jsonl"), day_tokens: cap, now: || NOON }.pass().unwrap()
        }
        fn log(&self) -> Vec<Value> {
            fs::read_to_string(self.path("state/worker.jsonl")).unwrap_or_default().lines().map(|l| serde_json::from_str(l).unwrap()).collect()
        }
        fn ends(&self) -> Vec<(String, String)> {
            self.log().iter().filter(|l| l["kind"] == "end").map(|l| (l["project"].as_str().unwrap().into(), l["decision"].as_str().unwrap().into())).collect()
        }
        fn last_pass_end(&self) -> Value {
            self.log().into_iter().filter(|l| l["kind"] == "pass-end").last().unwrap()
        }
    }

    #[test]
    fn takes_only_enrolled_plain_slug_projects() {
        let r = Rig::new();
        r.project("chosen", true);
        r.project("other", false);
        r.project("Upper", true);
        let work = r.path("p/m/secret");
        fs::create_dir_all(&work).unwrap();
        fs::write(work.join("DECISIONS.md"), "employer notes\n").unwrap();
        fs::write(work.join(MARKER), "").unwrap();
        std::os::unix::fs::symlink(&work, r.path("p/personal/linked")).unwrap();
        let f = r.fake();
        assert!(!r.pass(&f, 300_000), "a bad enrolled name needs a look");
        assert_eq!(f.calls.borrow().len(), 1, "only chosen was sent");
        assert_eq!(r.ends(), vec![("chosen".to_string(), "ok".to_string())]);
        let log = r.log();
        assert!(log.iter().any(|l| l["kind"] == "skip" && l["project"] == "linked"), "{log:?}");
        assert!(log.iter().any(|l| l["kind"] == "error" && l["project"] == "Upper"), "{log:?}");
        assert!(!r.path("wiki/pages/eversports").exists());
    }

    #[test]
    fn rows_and_trail_say_who_ran_what() {
        let r = Rig::new();
        r.project("chosen", true);
        let f = r.fake();
        assert!(r.pass(&f, 300_000));
        let row: Value = serde_json::from_str(fs::read_to_string(r.path("wiki/meta/usage/personal.jsonl")).unwrap().lines().next().unwrap()).unwrap();
        assert_eq!((row["trigger"].as_str(), row["input"].as_str().map(str::len)), (Some("worker"), Some(16)));
        let log = r.log();
        let start = log.iter().find(|l| l["kind"] == "start").unwrap();
        let end = log.iter().find(|l| l["kind"] == "end").unwrap();
        assert_eq!(start["runs"][0], row["run"], "run ids are logged before the run");
        assert_eq!(end["runs"][0]["record"]["charged_tokens"], 1000, "the proxy's full record is kept");
        let ing = r.ingest(&f);
        assert!(ing.git.run(&["log", "-1", "--format=%s"]).unwrap().contains("(worker)"));
        assert_eq!(r.last_pass_end()["spent_today"], 1000);
    }

    #[test]
    fn one_paid_ingest_per_input() {
        let r = Rig::new();
        let p = r.project("chosen", true);
        let f = r.fake();
        *f.result.borrow_mut() = r#"{"pages":[{"path":"Bad Name.md","content":"x"}]}"#.into();
        assert!(!r.pass(&f, 300_000));
        assert_eq!((f.calls.borrow().len(), r.ends()), (1, vec![("chosen".into(), "paid failure".into())]), "one run, no unattended retry");
        // Tried on this input: nothing more is spent, and yesterday's failure
        // does not keep the unit red.
        assert!(r.pass(&f, 300_000));
        assert_eq!(f.calls.borrow().len(), 1);
        assert_eq!(r.last_pass_end()["skipped"]["tried on this input"], 1);
        // Changed notes are a new input.
        fs::write(p.join("DECISIONS.md"), "## 2026-02-01 changed\n").unwrap();
        *f.result.borrow_mut() = GOOD.into();
        assert!(r.pass(&f, 300_000));
        assert_eq!(f.calls.borrow().len(), 2);
        // Ok and unchanged: nothing sent.
        assert!(r.pass(&f, 300_000));
        assert_eq!(f.calls.borrow().len(), 2);
    }

    #[test]
    fn a_killed_run_counts_as_paid_and_in_the_day() {
        let r = Rig::new();
        let p = r.project("chosen", true);
        let input = input_hash(&read_item(&p).unwrap());
        // A pass died after starting the run: its start line and the proxy's
        // record exist, the row does not.
        fs::write(r.path("state/worker.jsonl"), json!({"t": NOON - 60, "kind": "start", "project": "chosen", "input": input, "runs": ["dead1", "dead2"]}).to_string() + "\n").unwrap();
        fs::write(r.path("usage/dead1.json"), json!({"run": "dead1", "org": "personal", "command": "ingest", "requests": 2, "input_tokens": 1, "cache_write_tokens": 0, "cache_read_tokens": 0, "output_tokens": 1, "charged_tokens": 5000, "unsettled_requests": 1}).to_string()).unwrap();
        let f = r.fake();
        assert!(r.pass(&f, 300_000));
        assert!(f.calls.borrow().is_empty());
        assert_eq!(r.last_pass_end()["spent_today"], 5000);
    }

    #[test]
    fn a_failure_that_charged_nothing_stops_the_pass_and_is_retried() {
        let r = Rig::new();
        r.project("a", true);
        r.project("b", true);
        let f = r.fake();
        f.fail.set(true);
        f.charge.set(0);
        assert!(!r.pass(&f, 300_000));
        assert_eq!(r.ends(), vec![("a".to_string(), "failed without charge".to_string())], "b not reached");
        f.fail.set(false);
        f.charge.set(1000);
        assert!(r.pass(&f, 300_000));
        assert_eq!(r.ends().len(), 3, "a retried, b reached");
    }

    #[test]
    fn the_day_cap_stops_before_a_project_and_unknown_spend_stops_the_day() {
        let r = Rig::new();
        r.project("chosen", true);
        let f = r.fake();
        let start = |t: i64, run: &str| json!({"t": t, "kind": "start", "project": "earlier", "input": "x", "runs": [run]}).to_string() + "\n";
        let rec = |run: &str, n: i64| json!({"run": run, "org": "personal", "command": "ingest", "requests": 1, "input_tokens": 1, "cache_write_tokens": 0, "cache_read_tokens": 0, "output_tokens": 1, "charged_tokens": n, "unsettled_requests": 0}).to_string();
        fs::write(r.path("usage/big.json"), rec("big", 300_000)).unwrap();
        // Yesterday's spend does not count against today.
        fs::write(r.path("state/worker.jsonl"), start(NOON - 86400, "big")).unwrap();
        assert!(r.pass(&f, 300_000));
        assert_eq!(f.calls.borrow().len(), 1);
        // Today's does; the cap is met, so the changed project waits.
        fs::write(r.path("p/personal/chosen/DECISIONS.md"), "## 2026-02-01 changed\n").unwrap();
        fs::write(r.path("state/worker.jsonl"), start(NOON - 60, "big")).unwrap();
        assert!(r.pass(&f, 300_000));
        assert_eq!(f.calls.borrow().len(), 1);
        assert_eq!(r.last_pass_end()["skipped"]["not reached: day cap"], 1);
        // A record that cannot be read: spend unknown, nothing runs, exit 1.
        fs::write(r.path("usage/big.json"), "{").unwrap();
        assert!(!r.pass(&f, 300_000));
        assert_eq!(f.calls.borrow().len(), 1);
        assert!(r.last_pass_end()["stopped"].as_str().unwrap().contains("unknown"));
        // So is a record that names another run, or another org.
        fs::write(r.path("usage/big.json"), rec("other", 1)).unwrap();
        assert!(!r.pass(&f, 300_000));
        assert!(r.last_pass_end()["stopped"].as_str().unwrap().contains("for run other"));
        fs::write(r.path("usage/big.json"), rec("big", 1).replace("personal", "eversports")).unwrap();
        assert!(!r.pass(&f, 300_000));
        assert!(r.last_pass_end()["stopped"].as_str().unwrap().contains("org eversports"));
        assert_eq!(f.calls.borrow().len(), 1);
    }

    #[test]
    fn a_policy_refusal_stops_the_pass() {
        let r = Rig::new();
        r.project("a", true);
        r.project("b", true);
        let f = r.fake();
        f.refusal.set(Some("body"));
        f.charge.set(0);
        assert!(!r.pass(&f, 300_000));
        assert_eq!(r.ends(), vec![("a".to_string(), "policy refusal".to_string())]);
        assert!(r.last_pass_end()["stopped"].as_str().unwrap().contains("body"));
        // A budget refusal is the environment, not the agent.
        let r = Rig::new();
        r.project("a", true);
        let f = r.fake();
        f.refusal.set(Some("budget-day"));
        f.charge.set(0);
        assert!(!r.pass(&f, 300_000));
        assert_eq!(r.ends(), vec![("a".to_string(), "failed without charge".to_string())]);
    }

    #[test]
    fn an_unattended_run_rewrites_at_most_five_pages_and_commits_only_its_own() {
        let r = Rig::new();
        let p = r.project("chosen", true);
        let pages: Vec<String> = (0..6).map(|i| format!(r#"{{"path":"p{i}.md","content":"fact {i} ([source](https://example.org/x))."}}"#)).collect();
        let six = format!(r#"{{"pages":[{}]}}"#, pages.join(","));
        let mut f = r.fake();
        *f.result.borrow_mut() = six.clone();
        // By hand, six new pages are fine.
        r.ingest(&f).project(None, &p).unwrap();
        // Unattended, rewriting all six is refused.
        fs::write(p.join("DECISIONS.md"), "## 2026-02-01 changed\n").unwrap();
        f.stray = Some(r.path("wiki/stray.md"));
        assert!(!r.pass(&f, 300_000));
        let end = r.log().into_iter().find(|l| l["kind"] == "end").unwrap();
        assert!(end["result"].as_str().unwrap().contains("at most 5"), "{end}");
        let status = r.ingest(&f).git.run(&["status", "--porcelain"]).unwrap();
        assert_eq!(status.trim(), "?? stray.md", "the stray file is not the run's");
    }

    /// p-launcher writes the same name (p-launcher/wiki.go, wikiAutoMarker);
    /// pinned to the literal so a one-sided rename fails here.
    #[test]
    fn marker_name_is_the_contract_with_p_launcher() {
        assert_eq!(MARKER, ".wiki-auto");
    }

    #[test]
    fn marker_is_a_plain_file() {
        let r = Rig::new();
        let p = r.project("chosen", false);
        std::os::unix::fs::symlink(Path::new("/etc/hostname"), p.join(MARKER)).unwrap();
        let f = r.fake();
        assert!(r.pass(&f, 300_000));
        assert!(f.calls.borrow().is_empty());
    }
}
