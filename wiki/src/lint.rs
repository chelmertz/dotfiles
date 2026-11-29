//! `wiki lint`: a deterministic health check of the pages, per org. It
//! reports and never rewrites: broken links between pages, pages nothing
//! links to, pages that cite no source, and page names close enough to be
//! the same topic twice. Pages are read exactly as ingest reads them (same
//! names, no links followed), and links are parsed by ingest's own parser.

use std::collections::{BTreeMap, BTreeSet};
use std::path::{Component, Path, PathBuf};

use crate::ingest::{link_targets, read_pages};

#[derive(Debug, Default, PartialEq)]
pub struct Findings {
    /// The org's pages could not be read; nothing else was checked.
    pub unreadable: Option<String>,
    /// (page, link target as written)
    pub broken: Vec<(String, String)>,
    pub orphans: Vec<String>,
    pub uncited: Vec<String>,
    /// Pairs of page paths whose names differ by at most two edits.
    pub similar: Vec<(String, String)>,
}

impl Findings {
    pub fn is_empty(&self) -> bool {
        self.unreadable.is_none() && self.broken.is_empty() && self.orphans.is_empty() && self.uncited.is_empty() && self.similar.is_empty()
    }
}

/// The org's pages by path relative to `org_dir`, read by ingest's reader.
pub fn pages(org_dir: &Path) -> Result<BTreeMap<String, String>, String> {
    Ok(read_pages(org_dir)?.into_iter().map(|(k, v)| (k.strip_prefix("pages/").unwrap_or(&k).to_string(), v)).collect())
}

/// The page text with code blocks and code spans blanked out, so a link
/// shown as code is not taken for a link.
pub fn strip_code(c: &str) -> String {
    let mut out = String::with_capacity(c.len());
    let mut fence: Option<String> = None;
    for line in c.split_inclusive('\n') {
        let t = line.trim_start();
        if let Some(f) = &fence {
            if t.starts_with(f.as_str()) {
                fence = None;
            }
            out.push('\n');
            continue;
        }
        if t.starts_with("```") || t.starts_with("~~~") {
            let ch = t.chars().next().unwrap();
            fence = Some(t.chars().take_while(|&x| x == ch).collect());
            out.push('\n');
            continue;
        }
        // Inline spans: a run of n backticks closes at the next run of n.
        let chars: Vec<char> = line.chars().collect();
        let mut i = 0;
        while i < chars.len() {
            if chars[i] == '`' {
                let n = chars[i..].iter().take_while(|&&x| x == '`').count();
                let mut j = i + n;
                let close = loop {
                    if j >= chars.len() {
                        break None;
                    }
                    if chars[j] == '`' {
                        let m = chars[j..].iter().take_while(|&&x| x == '`').count();
                        if m == n {
                            break Some(j + m);
                        }
                        j += m;
                    } else {
                        j += 1;
                    }
                };
                if let Some(end) = close {
                    out.push(' ');
                    i = end;
                    continue;
                }
            }
            out.push(chars[i]);
            i += 1;
        }
    }
    out
}

/// Whether a line is a real footnote definition: `[^label]:` with a
/// non-empty label of no spaces. Its text is prose, not a link target.
fn footnote_def(line: &str) -> bool {
    let Some(rest) = line.trim_start().strip_prefix("[^") else { return false };
    let Some((label, _)) = rest.split_once("]:") else { return false };
    !label.is_empty() && !label.contains(|c: char| c.is_whitespace() || c == ']')
}

/// Obsidian wikilink targets: `[[name]]`, `[[name|alias]]`, `[[name#heading]]`.
pub fn wikilinks(c: &str) -> Vec<String> {
    let mut out = Vec::new();
    let mut rest = c;
    while let Some(i) = rest.find("[[") {
        let after = &rest[i + 2..];
        let Some(end) = after.find("]]") else { break };
        let t = after[..end].split(['|', '#']).next().unwrap_or("").trim();
        if !t.is_empty() {
            out.push(t.to_string());
        }
        rest = &after[end + 2..];
    }
    out
}

fn percent_decode(s: &str) -> String {
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'%' && i + 2 < b.len() {
            if let Some(v) = std::str::from_utf8(&b[i + 1..i + 3]).ok().and_then(|h| u8::from_str_radix(h, 16).ok()) {
                out.push(v);
                i += 3;
                continue;
            }
        }
        out.push(b[i]);
        i += 1;
    }
    String::from_utf8_lossy(&out).into_owned()
}

/// Resolves a Markdown link target against the directory of `page`, both
/// relative to the org dir; None if it climbs out of the org.
pub fn resolve(page: &str, target: &str) -> Option<String> {
    let target = target.trim_start_matches('<').trim_end_matches('>');
    let target = percent_decode(target.split('#').next().unwrap_or(""));
    let mut p: PathBuf = Path::new(page).parent().map(Path::to_path_buf).unwrap_or_default();
    for c in Path::new(&target).components() {
        match c {
            Component::Normal(s) => p.push(s),
            Component::CurDir => {}
            Component::ParentDir => {
                if !p.pop() {
                    return None;
                }
            }
            _ => return None,
        }
    }
    Some(p.to_string_lossy().to_string())
}

fn edit_distance(a: &str, b: &str) -> usize {
    let (a, b): (Vec<char>, Vec<char>) = (a.chars().collect(), b.chars().collect());
    let mut prev: Vec<usize> = (0..=b.len()).collect();
    for (i, ca) in a.iter().enumerate() {
        let mut cur = vec![i + 1];
        for (j, cb) in b.iter().enumerate() {
            cur.push((prev[j] + usize::from(ca != cb)).min(prev[j + 1] + 1).min(cur[j] + 1));
        }
        prev = cur;
    }
    prev[b.len()]
}

fn stem(path: &str) -> String {
    Path::new(path).file_stem().map(|s| s.to_string_lossy().to_string()).unwrap_or_default()
}

/// A wikilink names a page by its path without .md, or by its bare name.
fn find_wikilink(pages: &BTreeMap<String, String>, name: &str) -> Option<String> {
    let want = name.trim_end_matches(".md");
    pages.keys().find(|p| p.trim_end_matches(".md") == want).or_else(|| pages.keys().find(|p| stem(p) == want)).cloned()
}

pub fn lint(pages: &BTreeMap<String, String>) -> Findings {
    let mut f = Findings::default();
    let mut inbound: BTreeSet<String> = BTreeSet::new();
    for (page, text) in pages {
        let prose: String = strip_code(text).split_inclusive('\n').filter(|l| !footnote_def(l)).collect();
        let mut hit = |target: Option<String>, written: String, f: &mut Findings| match target {
            Some(p) if pages.contains_key(&p) => {
                if p != *page {
                    inbound.insert(p);
                }
            }
            _ => f.broken.push((page.clone(), written)),
        };
        // An unclosed `](` is not a link; what parsed before it still counts.
        for t in link_targets(&prose).unwrap_or_default() {
            if t.is_empty() || t.contains(':') || t.starts_with('#') {
                continue; // https and other schemes, or a heading on this page
            }
            hit(resolve(page, &t), t.clone(), &mut f);
        }
        for w in wikilinks(&prose) {
            hit(find_wikilink(pages, &w), format!("[[{w}]]"), &mut f);
        }
        if !text.to_lowercase().contains("source:") {
            f.uncited.push(page.clone());
        }
    }
    // A lone page has nothing to be linked from.
    if pages.len() > 1 {
        f.orphans = pages.keys().filter(|p| !inbound.contains(*p)).cloned().collect();
    }
    let names: Vec<&String> = pages.keys().collect();
    for (i, a) in names.iter().enumerate() {
        for b in &names[i + 1..] {
            let (sa, sb) = (stem(a), stem(b));
            if sa.len().min(sb.len()) >= 5 && edit_distance(&sa, &sb) <= 2 {
                f.similar.push(((*a).clone(), (*b).clone()));
            }
        }
    }
    f
}

pub fn render(org: &str, f: &Findings) -> String {
    let mut o = format!("== {org}\n");
    if f.is_empty() {
        o.push_str("  no findings\n");
    }
    if let Some(e) = &f.unreadable {
        o.push_str(&format!("  unreadable    {e}\n"));
    }
    for (p, t) in &f.broken {
        o.push_str(&format!("  broken link   {p} -> {t}\n"));
    }
    for p in &f.orphans {
        o.push_str(&format!("  orphan        {p} (no page links to it)\n"));
    }
    for p in &f.uncited {
        o.push_str(&format!("  no source     {p}\n"));
    }
    for (a, b) in &f.similar {
        o.push_str(&format!("  similar names {a} ~ {b}\n"));
    }
    o
}

/// Lints one org; an unreadable org is a finding, so the others still run.
pub fn lint_org(org_dir: &Path) -> Findings {
    match pages(org_dir) {
        Ok(p) => lint(&p),
        Err(e) => Findings { unreadable: Some(e), ..Default::default() },
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testutil::TempDir;
    use std::fs;

    fn map(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
        pairs.iter().map(|(k, v)| (k.to_string(), v.to_string())).collect()
    }

    #[test]
    fn resolution_decodes_and_stays_inside_the_org() {
        assert_eq!(resolve("tools/x.md", "../b.md#x").as_deref(), Some("b.md"));
        assert_eq!(resolve("x.md", "./a.md").as_deref(), Some("a.md"));
        assert_eq!(resolve("x.md", "my%20note.md").as_deref(), Some("my note.md"));
        assert_eq!(resolve("x.md", "<my note.md>").as_deref(), Some("my note.md"));
        assert_eq!(resolve("x.md", "../../etc.md"), None);
        assert_eq!(wikilinks("see [[restic-backup]] and [[tools/capped|capped]] or [[firefox#tabs]]"), ["restic-backup", "tools/capped", "firefox"]);
    }

    #[test]
    fn only_real_footnotes_are_skipped() {
        assert!(footnote_def("[^1]: See the PR") && footnote_def("[^note-a]: text"));
        assert!(!footnote_def("[^]: ../x.md") && !footnote_def("[^ x]: y") && !footnote_def("[a]: b.md"));
        let f = lint(&map(&[("a.md", "(source: s)\n[^]: gone.md\nsee [x][^]")]));
        assert_eq!(f.broken, [("a.md".to_string(), "gone.md".to_string())]);
    }

    #[test]
    fn code_footnotes_and_schemes_are_not_links() {
        let p = map(&[
            ("a.md", "(source: s) [b](b.md)\n[^1]: See the PR\nquote `](target)` and\n```\n[x](gone.md)\n```\n[w](https://x) [top](#h)"),
            ("b.md", "Source: s [a](a.md)"),
        ]);
        let f = lint(&p);
        assert!(f.broken.is_empty(), "{:?}", f.broken);
        assert!(f.uncited.is_empty(), "a capitalised 'Source:' counts: {:?}", f.uncited);
    }

    #[test]
    fn finds_broken_orphan_uncited_and_similar() {
        let p = map(&[
            ("restic-backup.md", "# r\nfacts (source: x DECISIONS.md) see [sync](syncthing.md) and [gone](missing.md) and [[nowhere]]"),
            ("syncthing.md", "# s\n(source: y GOTCHAS.md) back to [[restic-backup]]"),
            ("restic-backups.md", "# dup\nno citation here"),
            ("tools/capped.md", "# c\n(source: z) [up](../restic-backup.md)"),
        ]);
        let f = lint(&p);
        assert_eq!(f.broken, [("restic-backup.md".to_string(), "missing.md".to_string()), ("restic-backup.md".to_string(), "[[nowhere]]".to_string())]);
        assert_eq!(f.orphans, ["restic-backups.md", "tools/capped.md"]);
        assert_eq!(f.uncited, ["restic-backups.md"]);
        assert_eq!(f.similar, [("restic-backup.md".to_string(), "restic-backups.md".to_string())]);
        let out = render("personal", &f);
        assert!(out.contains("broken link   restic-backup.md -> missing.md") && out.contains("similar names"), "{out}");
    }

    #[test]
    fn self_links_do_not_rescue_an_orphan_and_short_names_are_not_similar() {
        let p = map(&[
            ("a.md", "(source: s) [me](a.md)"),
            ("git.md", "(source: s)"),
            ("gti.md", "(source: s) [a](a.md)"),
            ("self.md", "(source: s) [me](self.md)"),
            ("thunderbird.md", "(source: s) [b](thunderbolt.md)"),
            ("thunderbolt.md", "(source: s) [a](thunderbird.md)"),
        ]);
        let f = lint(&p);
        // self.md links only to itself, so it is still an orphan.
        assert_eq!(f.orphans, ["git.md", "gti.md", "self.md"]);
        // thunderbird/thunderbolt are three edits apart: different topics.
        assert!(f.similar.is_empty(), "{:?}", f.similar);
        assert!(lint(&map(&[("only.md", "(source: s)")])).is_empty());
    }

    #[test]
    fn reads_pages_as_ingest_does_and_reports_an_unreadable_org() {
        let t = TempDir::new();
        let d = t.path().join("personal");
        fs::create_dir_all(d.join("tools")).unwrap();
        fs::write(d.join("a.md"), "x").unwrap();
        fs::write(d.join("tools/b.md"), "y").unwrap();
        fs::write(d.join("notes.txt"), "z").unwrap();
        fs::write(d.join("Untitled 1.md"), "hand note").unwrap();
        std::os::unix::fs::symlink(d.join("a.md"), d.join("link.md")).unwrap();
        assert_eq!(pages(&d).unwrap().keys().cloned().collect::<Vec<_>>(), ["a.md", "tools/b.md"]);
        assert!(pages(&t.path().join("none")).unwrap().is_empty());
        // A symlinked org root is refused, as ingest refuses it.
        std::os::unix::fs::symlink(&d, t.path().join("eversports")).unwrap();
        let f = lint_org(&t.path().join("eversports"));
        assert!(f.unreadable.as_deref().is_some_and(|e| e.contains("not a plain directory")), "{f:?}");
        fs::write(d.join("bad.md"), b"\xff").unwrap();
        assert!(lint_org(&d).unreadable.is_some());
    }
}
