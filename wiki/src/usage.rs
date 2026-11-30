//! `wiki usage`: what the wiki's model runs cost over time, read from the
//! rows in meta/usage/<org>.jsonl (today only `wiki ingest` writes them).
//! Days and weeks are local time, as the user lives them.

use std::collections::BTreeMap;
use std::fs;
use std::path::Path;

use crate::run::Outcome;
use serde::Deserialize;
#[cfg(test)]
use serde::Serialize;

/// A stored row of meta/usage/<org>.jsonl, read leniently: org and command
/// stay the strings they are, so a row of an org or command this build does
/// not know (retired, or written by a newer build before a rollback) still
/// counts. The wrapper writes rows through the strict `ingest::UsageRow`.
#[derive(Debug, Deserialize)]
#[cfg_attr(test, derive(Serialize))]
pub struct StoredRow {
    pub org: String,
    pub command: String,
    #[serde(default)]
    pub start: String,
    pub outcome: Outcome,
    #[serde(default)]
    pub usage: Option<StoredUsage>,
    #[serde(default)]
    pub usage_error: Option<String>,
    /// "worker" for unattended runs; absent (hand) on older rows.
    #[serde(default)]
    pub trigger: Option<String>,
}

#[derive(Debug, Deserialize)]
#[cfg_attr(test, derive(Serialize))]
pub struct StoredUsage {
    pub charged_tokens: i64,
}

/// Days since 1970-01-01 for a civil date (Howard Hinnant's algorithm).
pub fn days_from_civil(y: i64, m: i64, d: i64) -> i64 {
    let y = if m <= 2 { y - 1 } else { y };
    let era = y.div_euclid(400);
    let yoe = y - era * 400;
    let mp = (m + 9) % 12;
    let doy = (153 * mp + 2) / 5 + d - 1;
    let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
    era * 146097 + doe - 719468
}

/// The civil date of a day number.
pub fn civil_from_days(z: i64) -> (i64, i64, i64) {
    let z = z + 719468;
    let era = z.div_euclid(146097);
    let doe = z - era * 146097;
    let yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = doy - (153 * mp + 2) / 5 + 1;
    let m = if mp < 10 { mp + 3 } else { mp - 9 };
    (if m <= 2 { yoe + era * 400 + 1 } else { yoe + era * 400 }, m, d)
}

/// YYYY-MM-DD to a day number.
pub fn parse_date(s: &str) -> Result<i64, String> {
    let p: Vec<&str> = s.split('-').collect();
    let bad = || format!("{s:?}: not a date in the form YYYY-MM-DD");
    if p.len() != 3 || p[0].len() != 4 || p[1].len() != 2 || p[2].len() != 2 || !p.iter().all(|x| x.bytes().all(|b| b.is_ascii_digit())) {
        return Err(bad());
    }
    let (y, m, d): (i64, i64, i64) = (p[0].parse().map_err(|_| bad())?, p[1].parse().map_err(|_| bad())?, p[2].parse().map_err(|_| bad())?);
    if !(1..=12).contains(&m) || !(1..=31).contains(&d) || civil_from_days(days_from_civil(y, m, d)) != (y, m, d) {
        return Err(bad());
    }
    Ok(days_from_civil(y, m, d))
}

pub fn ymd(day: i64) -> String {
    let (y, m, d) = civil_from_days(day);
    format!("{y:04}-{m:02}-{d:02}")
}

/// The Monday starting the week a day falls in (1970-01-01 was a Thursday).
pub fn week_start(day: i64) -> i64 {
    day - (day + 3).rem_euclid(7)
}

/// Every row of every org's usage file, plus how many lines could not be read.
pub fn load(usage_dir: &Path) -> Result<(Vec<StoredRow>, usize), String> {
    let mut rows = Vec::new();
    let mut bad = 0;
    let rd = match fs::read_dir(usage_dir) {
        Ok(rd) => rd,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => return Ok((rows, 0)),
        Err(e) => return Err(format!("{}: {e}", usage_dir.display())),
    };
    // Regular files only: no symlinks, no FIFOs that would block the read.
    let mut files: Vec<_> = rd
        .filter_map(Result::ok)
        .filter(|e| e.file_type().is_ok_and(|t| t.is_file()))
        .map(|e| e.path())
        .filter(|p| p.extension().is_some_and(|x| x == "jsonl"))
        .collect();
    files.sort();
    for f in files {
        // A torn byte spoils its line, not the whole report.
        let bytes = fs::read(&f).map_err(|e| format!("{}: {e}", f.display()))?;
        let text = String::from_utf8_lossy(&bytes);
        for line in text.lines().filter(|l| !l.trim().is_empty()) {
            match serde_json::from_str::<StoredRow>(line) {
                Ok(r) => rows.push(r),
                Err(_) => bad += 1,
            }
        }
    }
    Ok((rows, bad))
}

/// The local calendar day of a run's start, as a day number.
fn day_of(r: &StoredRow) -> Option<i64> {
    local_day(r.start.parse::<i64>().ok()?)
}

/// The local civil date of a Unix time, as a day number.
pub fn local_day(secs: i64) -> Option<i64> {
    let t: libc::time_t = secs.try_into().ok()?;
    // SAFETY: localtime_r writes only into the tm we pass.
    let mut tm: libc::tm = unsafe { std::mem::zeroed() };
    if unsafe { libc::localtime_r(&t, &mut tm) }.is_null() {
        return None;
    }
    Some(days_from_civil(tm.tm_year as i64 + 1900, tm.tm_mon as i64 + 1, tm.tm_mday as i64))
}

#[derive(Default, Debug, PartialEq)]
pub struct Tally {
    pub runs: u64,
    pub failed: u64,
    pub tokens: i64,
    pub failed_tokens: i64,
}

impl Tally {
    fn add(&mut self, r: &StoredRow) {
        let t = r.usage.as_ref().map_or(0, |u| u.charged_tokens);
        self.runs += 1;
        self.tokens += t;
        if !r.outcome.is_ok() {
            self.failed += 1;
            self.failed_tokens += t;
        }
    }
}

#[derive(Default, Debug)]
pub struct Report {
    pub by_org: BTreeMap<String, Tally>,
    pub by_command: BTreeMap<(String, String), Tally>,
    pub by_week: BTreeMap<(i64, String), Tally>,
    /// (org, outcome kind: the text before the first ':') of every run that was not ok.
    pub failures: BTreeMap<(String, String), u64>,
    /// Runs without a readable start: counted, but in no week, and left out
    /// entirely when --since asks for a period they cannot be placed in.
    pub undated: u64,
    /// Runs with no proxy record, so their tokens are unknown (counted as 0).
    pub unmetered: u64,
    /// Runs whose proxy record existed but was not taken (unreadable, or
    /// about another run): tokens spent but unknown (counted as 0).
    pub usage_errors: u64,
}

pub fn report(rows: &[StoredRow], since: Option<i64>) -> Report {
    let mut rep = Report::default();
    for r in rows {
        let day = day_of(r);
        if let Some(s) = since {
            if day.is_none_or(|d| d < s) {
                if day.is_none() {
                    rep.undated += 1;
                }
                continue;
            }
        }
        match (&r.usage, &r.usage_error) {
            (_, Some(_)) => rep.usage_errors += 1,
            (None, None) => rep.unmetered += 1,
            (Some(_), None) => {}
        }
        rep.by_org.entry(r.org.clone()).or_default().add(r);
        let cmd = match r.trigger.as_deref() {
            None | Some("hand") => r.command.clone(),
            Some(t) => format!("{} ({t})", r.command),
        };
        rep.by_command.entry((r.org.clone(), cmd)).or_default().add(r);
        match day {
            Some(d) => rep.by_week.entry((week_start(d), r.org.clone())).or_default().add(r),
            None => rep.undated += 1,
        }
        if !r.outcome.is_ok() {
            *rep.failures.entry((r.org.clone(), r.outcome.kind().to_string())).or_default() += 1;
        }
    }
    rep
}

pub fn render(rep: &Report, bad_lines: usize) -> String {
    let mut o = String::new();
    let row = |o: &mut String, label: String, t: &Tally| {
        o.push_str(&format!("  {label:<28} {:>5} runs {:>12} tokens   {:>3} failed ({} tokens)\n", t.runs, t.tokens, t.failed, t.failed_tokens));
    };
    if rep.by_org.is_empty() {
        o.push_str("no runs recorded\n");
    } else {
        o.push_str("by org\n");
        for (org, t) in &rep.by_org {
            row(&mut o, org.clone(), t);
        }
        o.push_str("by org and command\n");
        for ((org, cmd), t) in &rep.by_command {
            row(&mut o, format!("{org} {cmd}"), t);
        }
        o.push_str("by week (starting Monday, local time)\n");
        for ((w, org), t) in &rep.by_week {
            row(&mut o, format!("{} {org}", ymd(*w)), t);
        }
    }
    if !rep.failures.is_empty() {
        o.push_str("runs that were not ok, by kind\n");
        for ((org, k), n) in &rep.failures {
            o.push_str(&format!("  {:<28} {n:>5}\n", format!("{org} {k}")));
        }
    }
    if rep.undated > 0 {
        o.push_str(&format!("{} runs without a start time (in no week; left out when --since is given)\n", rep.undated));
    }
    if rep.unmetered > 0 {
        o.push_str(&format!("{} runs with no proxy record: their tokens are unknown and counted as 0\n", rep.unmetered));
    }
    if rep.usage_errors > 0 {
        o.push_str(&format!("{} runs whose proxy record could not be taken: tokens spent but unknown, counted as 0 (see usage_error in the row)\n", rep.usage_errors));
    }
    if bad_lines > 0 {
        o.push_str(&format!("{bad_lines} unreadable lines in the usage files (not counted)\n"));
    }
    o
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testutil::TempDir;

    fn row(org: &str, cmd: &str, start: &str, outcome: &str, tokens: Option<i64>) -> StoredRow {
        StoredRow {
            command: cmd.into(),
            org: org.into(),
            start: start.into(),
            outcome: Outcome::from(outcome.to_string()),
            usage: tokens.map(|t| StoredUsage { charged_tokens: t }),
            usage_error: None,
            trigger: None,
        }
    }

    #[test]
    fn reads_rows_the_wrapper_wrote_and_rows_this_build_does_not_know() {
        // A real row from meta/usage/personal.jsonl, as ingest wrote it.
        let real = r#"{"run":"mi2x0k3a9f","command":"ingest","org":"personal","source":"p/restic","start":"1795000000","end":"1795000100","outcome":"ok","pages":2,"usage":{"run":"mi2x0k3a9f","org":"personal","command":"ingest","model":"claude-sonnet-5-5","requests":3,"input_tokens":6,"cache_write_tokens":4187,"cache_read_tokens":7860,"output_tokens":217,"charged_tokens":4410,"unsettled_requests":0}}"#;
        let r: StoredRow = serde_json::from_str(real).unwrap();
        assert_eq!((r.org.as_str(), r.usage.as_ref().unwrap().charged_tokens, r.outcome.is_ok()), ("personal", 4410, true));
        // The strict writer type reads it too, as a hand run (it predates the
        // trigger), and writes the same bytes back plus the trigger.
        let strict: crate::ingest::UsageRow = serde_json::from_str(real).unwrap();
        assert_eq!(serde_json::to_string(&strict).unwrap(), real.strip_suffix('}').unwrap().to_string() + r#","trigger":"hand"}"#);
        // A worker row is counted apart from hand runs.
        let worker: StoredRow = serde_json::from_str(&real.replace(r#""pages":2"#, r#""pages":2,"trigger":"worker""#)).unwrap();
        let rep = report(&[worker, serde_json::from_str(real).unwrap()], None);
        assert_eq!((rep.by_command[&("personal".into(), "ingest (worker)".into())].tokens, rep.by_command[&("personal".into(), "ingest".into())].tokens), (4410, 4410));
        // An org this build does not know still counts, under its own name.
        let retired: StoredRow = serde_json::from_str(&real.replace("personal", "acme")).unwrap();
        let rep = report(&[retired], None);
        assert_eq!(rep.by_org["acme"].tokens, 4410);
        // A record the wrapper could not take is counted apart from "no record".
        let mut lost = row("personal", "ingest", "1", "ok", None);
        lost.usage_error = Some("proxy record unreadable".into());
        let rep = report(&[lost, row("personal", "ingest", "1", "ok", None)], None);
        assert_eq!((rep.usage_errors, rep.unmetered), (1, 1));
        assert!(render(&rep, 0).contains("1 runs whose proxy record could not be taken"));
    }

    #[test]
    fn dates_round_trip_and_weeks_start_monday() {
        assert_eq!(days_from_civil(1970, 1, 1), 0);
        assert_eq!(parse_date("2026-11-29").unwrap(), days_from_civil(2026, 11, 29));
        for d in [-1000, 0, 19000, 20786, 30000] {
            assert_eq!(days_from_civil(civil_from_days(d).0, civil_from_days(d).1, civil_from_days(d).2), d);
        }
        // 2026-11-29 is a Sunday; its week starts Monday 2026-11-23.
        assert_eq!(ymd(week_start(parse_date("2026-11-29").unwrap())), "2026-11-23");
        assert_eq!(ymd(week_start(parse_date("2026-11-23").unwrap())), "2026-11-23");
        for bad in ["2026-02-30", "2026-13-01", "26-11-29", "2026-11-9", "x", "+026-11-29", "2026-+1-+9"] {
            assert!(parse_date(bad).is_err(), "{bad}");
        }
    }

    #[test]
    fn tallies_split_by_org_command_week_and_failure() {
        let mon = days_from_civil(2026, 11, 23) * 86400 + 12 * 3600; // noon UTC: the same day in any zone within 11 h
        let rows = vec![
            row("personal", "ingest", &mon.to_string(), "ok", Some(100)),
            row("personal", "ingest", &(mon + 86400).to_string(), "rejected: \"a.md\": image", Some(40)),
            row("eversports", "ingest", &(mon + 7 * 86400).to_string(), "ok", Some(7)),
            row("personal", "ingest", "garbage", "starter: socket gone", None),
        ];
        let rep = report(&rows, None);
        assert_eq!(rep.by_org["personal"], Tally { runs: 3, failed: 2, tokens: 140, failed_tokens: 40 });
        assert_eq!(rep.by_org["eversports"].tokens, 7);
        let w = days_from_civil(2026, 11, 23);
        assert_eq!(rep.by_week[&(w, "personal".into())].runs, 2);
        assert_eq!(rep.by_week[&(w + 7, "eversports".into())].runs, 1);
        assert_eq!(rep.failures[&("personal".to_string(), "rejected".to_string())], 1);
        assert_eq!(rep.failures[&("personal".to_string(), "starter".to_string())], 1);
        assert_eq!((rep.undated, rep.unmetered), (1, 1));
        let out = render(&rep, 2);
        assert!(out.contains("2026-11-23 personal") && out.contains("2 unreadable lines") && out.contains("1 runs without a start time"), "{out}");
        assert!(out.contains("personal rejected") && out.contains("1 runs with no proxy record"), "{out}");
    }

    #[test]
    fn since_drops_earlier_runs() {
        let d = days_from_civil(2026, 11, 28);
        let noon = |day: i64| (day * 86400 + 12 * 3600).to_string();
        let rows = vec![row("personal", "ingest", &noon(d - 1), "ok", Some(5)), row("personal", "ingest", &noon(d), "ok", Some(9))];
        let rep = report(&rows, Some(d));
        assert_eq!(rep.by_org["personal"].tokens, 9);
        // An undated row cannot be placed in the period, so it stays out of it.
        let undated = vec![row("personal", "ingest", "", "ok", Some(5_000_000))];
        let rep = report(&undated, Some(d));
        assert!(rep.by_org.is_empty());
        assert_eq!(rep.undated, 1);
    }

    /// Runs in a child process with its own TZ (see days_are_local_time),
    /// so no other test's clock changes under it.
    #[test]
    #[ignore]
    fn tz_probe() {
        let secs: i64 = std::env::var("WIKI_TZ_PROBE_SECS").unwrap().parse().unwrap();
        println!("DAY={}", local_day(secs).unwrap());
    }

    #[test]
    fn days_are_local_time() {
        // 23:30 UTC on Sunday 2026-11-22 is already Monday in CET. POSIX zone
        // strings need no tz database, so this holds in the nix build too.
        let secs = days_from_civil(2026, 11, 22) * 86400 + 23 * 3600 + 30 * 60;
        let day_in = |tz: &str| -> i64 {
            let out = std::process::Command::new(std::env::current_exe().unwrap())
                .args(["usage::tests::tz_probe", "--exact", "--ignored", "--nocapture"])
                .env("TZ", tz)
                .env("WIKI_TZ_PROBE_SECS", secs.to_string())
                .output()
                .unwrap();
            let text = String::from_utf8_lossy(&out.stdout);
            // The probe's line can share a line with the harness's "test ... ".
            let day = text.split("DAY=").nth(1).unwrap_or_else(|| panic!("{text}"));
            day.chars().take_while(|c| c.is_ascii_digit() || *c == '-').collect::<String>().parse().unwrap()
        };
        assert_eq!(day_in("CET-1"), days_from_civil(2026, 11, 23));
        assert_eq!(day_in("UTC0"), days_from_civil(2026, 11, 22));
    }

    #[test]
    fn load_reads_every_org_and_counts_bad_lines() {
        let t = TempDir::new();
        let dir = t.path().join("usage");
        fs::create_dir_all(&dir).unwrap();
        let a = serde_json::to_string(&row("personal", "ingest", "100", "ok", Some(1))).unwrap();
        let b = serde_json::to_string(&row("eversports", "ingest", "200", "ok", None)).unwrap();
        fs::write(dir.join("personal.jsonl"), format!("{a}\nnot json\n\n")).unwrap();
        fs::write(dir.join("eversports.jsonl"), format!("{b}\n")).unwrap();
        fs::write(dir.join("notes.txt"), "ignored").unwrap();
        // A torn byte spoils one line; a link and a FIFO are never read.
        fs::write(dir.join("torn.jsonl"), b"\xff\xfe\n").unwrap();
        std::os::unix::fs::symlink(dir.join("personal.jsonl"), dir.join("link.jsonl")).unwrap();
        let fifo = std::ffi::CString::new(dir.join("pipe.jsonl").to_str().unwrap()).unwrap();
        assert_eq!(unsafe { libc::mkfifo(fifo.as_ptr(), 0o600) }, 0);
        let (rows, bad) = load(&dir).unwrap();
        assert_eq!((rows.len(), bad), (2, 2));
        assert_eq!(load(&t.path().join("missing")).unwrap().0.len(), 0);
        assert!(render(&report(&[], None), 0).contains("no runs recorded"));
    }
}
