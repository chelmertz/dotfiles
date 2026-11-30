//! The query log: one line per `wiki query` in ~/.local/state/wiki/queries.jsonl,
//! kept indefinitely, so what sessions searched for and what found no page
//! can be read back next to token usage (`wiki usage`). A search that finds
//! no page is a candidate topic for the wiki.

use std::collections::BTreeMap;
use std::fs::{self, OpenOptions};
use std::io::Write;
use std::path::Path;

use serde::{Deserialize, Serialize};

use crate::usage::{local_day, ymd};

#[derive(Debug, Serialize, Deserialize, PartialEq)]
pub struct Entry {
    /// Unix seconds.
    pub t: i64,
    /// The ~/p project the session ran in ("personal/obsidian"), or "-" outside ~/p.
    pub project: String,
    pub words: String,
    /// Sections found among the wiki's pages, and among the vault notes.
    pub pages: usize,
    pub vault: usize,
}

/// The project label for a session in `cwd`: its first two path parts under
/// `p_root`, or "-" outside it.
pub fn project_of(p_root: &Path, cwd: &Path) -> String {
    match cwd.strip_prefix(p_root) {
        Ok(rel) => {
            let parts: Vec<_> = rel.iter().take(2).map(|p| p.to_string_lossy().into_owned()).collect();
            if parts.is_empty() { "-".into() } else { parts.join("/") }
        }
        Err(_) => "-".into(),
    }
}

/// Appends one line. A single write on an O_APPEND file, so concurrent
/// sessions cannot interleave inside a line.
pub fn append(log: &Path, e: &Entry) -> Result<(), String> {
    if let Some(dir) = log.parent() {
        fs::create_dir_all(dir).map_err(|err| format!("{}: {err}", dir.display()))?;
    }
    let mut line = serde_json::to_string(e).map_err(|err| err.to_string())?;
    line.push('\n');
    let mut f = OpenOptions::new().create(true).append(true).open(log).map_err(|err| format!("{}: {err}", log.display()))?;
    f.write_all(line.as_bytes()).map_err(|err| format!("{}: {err}", log.display()))
}

/// Every readable entry, and the count of lines that were not. A missing
/// log is an empty one.
pub fn load(log: &Path) -> Result<(Vec<Entry>, usize), String> {
    let text = match fs::read_to_string(log) {
        Ok(t) => t,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => return Ok((Vec::new(), 0)),
        Err(e) => return Err(format!("{}: {e}", log.display())),
    };
    let mut out = Vec::new();
    let mut bad = 0;
    for l in text.lines().filter(|l| !l.trim().is_empty()) {
        match serde_json::from_str(l) {
            Ok(e) => out.push(e),
            Err(_) => bad += 1,
        }
    }
    Ok((out, bad))
}

#[derive(Default, Debug, PartialEq)]
pub struct Tally {
    pub queries: u64,
    pub no_page: u64,
}

#[derive(Debug, PartialEq)]
pub struct Miss {
    pub words: String,
    pub times: u64,
    pub last_day: i64,
    pub projects: Vec<String>,
}

#[derive(Default, Debug)]
pub struct Report {
    pub total: Tally,
    pub by_project: BTreeMap<String, Tally>,
    /// Searches that found no page, the same words (case and spacing aside)
    /// counted together, most often first.
    pub misses: Vec<Miss>,
}

pub fn report(entries: &[Entry], since: Option<i64>) -> Report {
    let mut rep = Report::default();
    let mut misses: BTreeMap<String, Miss> = BTreeMap::new();
    for e in entries {
        let Some(day) = local_day(e.t) else { continue };
        if since.is_some_and(|s| day < s) {
            continue;
        }
        let miss = e.pages == 0;
        for t in [&mut rep.total, rep.by_project.entry(e.project.clone()).or_default()] {
            t.queries += 1;
            t.no_page += miss as u64;
        }
        if miss {
            let key = e.words.split_whitespace().collect::<Vec<_>>().join(" ").to_lowercase();
            let m = misses.entry(key.clone()).or_insert(Miss { words: key, times: 0, last_day: day, projects: Vec::new() });
            m.times += 1;
            m.last_day = m.last_day.max(day);
            if !m.projects.contains(&e.project) {
                m.projects.push(e.project.clone());
            }
        }
    }
    rep.misses = misses.into_values().collect();
    rep.misses.sort_by(|a, b| b.times.cmp(&a.times).then(b.last_day.cmp(&a.last_day)).then(a.words.cmp(&b.words)));
    rep
}

/// Misses printed in full up to this many; the rest are counted.
pub const MISSES_SHOWN: usize = 30;

pub fn render(rep: &Report, bad_lines: usize) -> String {
    let mut o = String::from("\nqueries (wiki query, from every session)\n");
    if rep.total.queries == 0 {
        o.push_str("  none recorded\n");
    } else {
        let row = |o: &mut String, label: &str, t: &Tally| {
            o.push_str(&format!("  {label:<28} {:>5} queries {:>5} found no page\n", t.queries, t.no_page));
        };
        row(&mut o, "all", &rep.total);
        o.push_str("by project\n");
        for (p, t) in &rep.by_project {
            row(&mut o, p, t);
        }
    }
    if !rep.misses.is_empty() {
        o.push_str("searches that found no page (candidate wiki topics), most often first\n");
        for m in rep.misses.iter().take(MISSES_SHOWN) {
            o.push_str(&format!("  {:>3}x  last {}  {:?}  ({})\n", m.times, ymd(m.last_day), m.words, m.projects.join(", ")));
        }
        if rep.misses.len() > MISSES_SHOWN {
            o.push_str(&format!("  and {} more\n", rep.misses.len() - MISSES_SHOWN));
        }
    }
    if bad_lines > 0 {
        o.push_str(&format!("{bad_lines} unreadable lines in the query log (not counted)\n"));
    }
    o
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testutil::TempDir;
    use crate::usage::{days_from_civil, parse_date};

    /// Noon UTC on 2026-11-30 plus `days`: the same local day in any zone
    /// within 12 hours of UTC.
    fn t(days: i64) -> i64 {
        (parse_date("2026-11-30").unwrap() + days) * 86_400 + 12 * 3600
    }

    fn e(day: i64, project: &str, words: &str, pages: usize) -> Entry {
        Entry { t: t(day), project: project.into(), words: words.into(), pages, vault: 0 }
    }

    #[test]
    fn project_is_the_first_two_parts_under_p() {
        let p = Path::new("/home/u/p");
        assert_eq!(project_of(p, Path::new("/home/u/p/m/booking/repo/src")), "m/booking");
        assert_eq!(project_of(p, Path::new("/home/u/p/personal")), "personal");
        assert_eq!(project_of(p, Path::new("/home/u/p")), "-");
        assert_eq!(project_of(p, Path::new("/tmp")), "-");
    }

    #[test]
    fn appended_lines_read_back_and_bad_lines_are_counted() {
        let d = TempDir::new();
        let log = d.path().join("state/queries.jsonl");
        assert_eq!(load(&log).unwrap(), (Vec::new(), 0), "a missing log is empty");
        let a = e(0, "personal/obsidian", "restic prune", 0);
        let b = e(1, "m/booking", "court pricing", 3);
        append(&log, &a).unwrap();
        append(&log, &b).unwrap();
        let mut text = fs::read_to_string(&log).unwrap();
        text.push_str("not json\n");
        fs::write(&log, text).unwrap();
        assert_eq!(load(&log).unwrap(), (vec![a, b], 1));
    }

    #[test]
    fn misses_group_by_words_and_sort_by_count() {
        let rows = [
            e(0, "personal/obsidian", "Restic  prune", 0),
            e(2, "m/booking", "restic prune", 0),
            e(1, "personal/obsidian", "gitleaks baseline", 0),
            e(1, "personal/obsidian", "court pricing", 2),
            e(-5, "m/booking", "old miss", 0),
            e(-1, "m/booking", "the day before", 0),
            // Found only in the vault notes: still no page, so still a miss.
            Entry { vault: 4, ..e(0, "m/booking", "slack only", 0) },
        ];
        let rep = report(&rows, Some(parse_date("2026-11-30").unwrap()));
        assert_eq!(rep.total, Tally { queries: 5, no_page: 4 });
        assert_eq!(rep.by_project["personal/obsidian"], Tally { queries: 3, no_page: 2 });
        assert_eq!(rep.by_project["m/booking"], Tally { queries: 2, no_page: 2 });
        let words: Vec<&str> = rep.misses.iter().map(|m| m.words.as_str()).collect();
        assert_eq!(words, ["restic prune", "gitleaks baseline", "slack only"], "--since drops the misses before its day; ties go to the later day");
        assert_eq!(rep.misses[0].times, 2);
        assert_eq!(rep.misses[0].last_day, days_from_civil(2026, 12, 2));
        assert_eq!(rep.misses[0].projects, ["personal/obsidian", "m/booking"]);
        let out = render(&rep, 2);
        assert!(out.contains("    2x  last 2026-12-02  \"restic prune\"  (personal/obsidian, m/booking)\n"), "{out}");
        assert!(out.contains("  all                              5 queries     4 found no page\n"), "{out}");
        assert!(out.contains("2 unreadable lines in the query log"), "{out}");
        assert!(render(&report(&[], None), 0).contains("none recorded"));
    }

    #[test]
    fn long_miss_lists_are_cut_and_counted() {
        let rows: Vec<Entry> = (0..MISSES_SHOWN + 3).map(|i| e(0, "-", &format!("w{i}"), 0)).collect();
        let out = render(&report(&rows, None), 0);
        assert_eq!(out.matches("1x  last").count(), MISSES_SHOWN);
        assert!(out.contains("and 3 more"), "{out}");
    }
}
