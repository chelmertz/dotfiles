//! What every program here says about one run: the org it is charged to,
//! the command it is, its id and how it ended. Each is a type whose only constructors validate, so
//! a misspelling is a compile error, and the stored form stays the string
//! it always was. Writes go through these types; `wiki usage` reads stored
//! rows leniently (usage.rs), so a row of an org this build does not know
//! still counts.

use serde::{Deserialize, Serialize};
use std::fmt;

/// Who a run's tokens and pages belong to (DECISIONS 2026-11-28 "org values").
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Org {
    Personal,
    Eversports,
}

impl Org {
    pub const ALL: [Org; 2] = [Org::Personal, Org::Eversports];

    pub fn as_str(self) -> &'static str {
        match self {
            Org::Personal => "personal",
            Org::Eversports => "eversports",
        }
    }

    /// The org of a ~/p namespace: m/ is the employer, personal/ is personal.
    pub fn of_namespace(ns: &str) -> Option<Org> {
        match ns {
            "m" => Some(Org::Eversports),
            "personal" => Some(Org::Personal),
            _ => None,
        }
    }
}

impl std::str::FromStr for Org {
    type Err = String;
    fn from_str(s: &str) -> Result<Org, String> {
        Org::ALL.into_iter().find(|o| o.as_str() == s).ok_or_else(|| format!("bad org {s:?}"))
    }
}

impl fmt::Display for Org {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// What a run is for. `JailCheck` runs are never forwarded to Anthropic;
/// jail-check.sh starts them with `--command jail-check`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(rename_all = "kebab-case")]
pub enum Command {
    Ingest,
    JailCheck,
}

impl Command {
    pub const ALL: [Command; 2] = [Command::Ingest, Command::JailCheck];

    pub fn as_str(self) -> &'static str {
        match self {
            Command::Ingest => "ingest",
            Command::JailCheck => "jail-check",
        }
    }
}

impl std::str::FromStr for Command {
    type Err = String;
    fn from_str(s: &str) -> Result<Command, String> {
        Command::ALL.into_iter().find(|c| c.as_str() == s).ok_or_else(|| format!("bad command {s:?}"))
    }
}

impl fmt::Display for Command {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// Who started an ingest: the user by hand, or `wiki worker` unattended.
/// Rows from before the worker carry none and are read as `Hand`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Trigger {
    #[default]
    Hand,
    Worker,
}

/// [0-9a-z]{1,22}: a unit instance name that needs no escaping, and with
/// AGENT_USER_PREFIX within the 31 characters systemd accepts as a user name.
#[derive(Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
#[serde(try_from = "String", into = "String")]
pub struct RunId(String);

pub fn valid_run_id(s: &str) -> bool {
    !s.is_empty() && s.len() <= 22 && s.bytes().all(|b| b.is_ascii_digit() || b.is_ascii_lowercase())
}

impl RunId {
    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl TryFrom<String> for RunId {
    type Error = String;
    fn try_from(s: String) -> Result<RunId, String> {
        if valid_run_id(&s) { Ok(RunId(s)) } else { Err(format!("bad run id {s:?}")) }
    }
}

impl TryFrom<&str> for RunId {
    type Error = String;
    fn try_from(s: &str) -> Result<RunId, String> {
        RunId::try_from(s.to_string())
    }
}

impl From<RunId> for String {
    fn from(r: RunId) -> String {
        r.0
    }
}

impl fmt::Display for RunId {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(&self.0)
    }
}

/// Text from an agent or a tool, made safe for a terminal and a commit
/// message: control and invisible characters become '?'.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Printable(String);

impl Printable {
    pub fn new(s: &str) -> Printable {
        Printable(s.chars().map(|c| if c.is_control() || hidden_char(c) { '?' } else { c }).collect())
    }

    pub fn as_str(&self) -> &str {
        &self.0
    }
}

impl fmt::Display for Printable {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(&self.0)
    }
}

/// Invisible or direction-changing characters that could hide text.
pub fn hidden_char(c: char) -> bool {
    (c.is_control() && c != '\n') || matches!(c, '\u{200B}'..='\u{200F}' | '\u{202A}'..='\u{202E}' | '\u{2060}'..='\u{2069}' | '\u{FEFF}')
}

/// How one run ended. Stored as "ok" or "<kind>: <detail>", the form rows
/// have always had.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(from = "String", into = "String")]
pub enum Outcome {
    Ok,
    /// The starter could not be asked.
    Starter(Printable),
    /// The starter or the agent unit failed.
    RunFailed(Printable),
    /// The result broke the page rules.
    Rejected(Printable),
    /// Writing the pages failed.
    WriteFailed(Printable),
    /// A stored outcome of no kind this build knows; only read, never made.
    Other(Unknown),
}

/// Built only by reading a stored outcome.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Unknown(String);

const KINDS: [&str; 4] = ["starter", "run failed", "rejected", "write failed"];

impl Outcome {
    pub fn is_ok(&self) -> bool {
        matches!(self, Outcome::Ok)
    }

    /// The text before the first ':', as `wiki usage` groups failures.
    pub fn kind(&self) -> &str {
        match self {
            Outcome::Ok => "ok",
            Outcome::Starter(_) => KINDS[0],
            Outcome::RunFailed(_) => KINDS[1],
            Outcome::Rejected(_) => KINDS[2],
            Outcome::WriteFailed(_) => KINDS[3],
            Outcome::Other(u) => u.0.split(':').next().unwrap_or("").trim(),
        }
    }
}

impl From<String> for Outcome {
    fn from(s: String) -> Outcome {
        if s == "ok" {
            return Outcome::Ok;
        }
        let detail = |k: &str| s.strip_prefix(k).and_then(|r| r.strip_prefix(": ")).map(Printable::new);
        if let Some(d) = detail(KINDS[0]) {
            Outcome::Starter(d)
        } else if let Some(d) = detail(KINDS[1]) {
            Outcome::RunFailed(d)
        } else if let Some(d) = detail(KINDS[2]) {
            Outcome::Rejected(d)
        } else if let Some(d) = detail(KINDS[3]) {
            Outcome::WriteFailed(d)
        } else {
            Outcome::Other(Unknown(Printable::new(&s).0))
        }
    }
}

impl fmt::Display for Outcome {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        match self {
            Outcome::Ok => f.write_str("ok"),
            Outcome::Starter(d) | Outcome::RunFailed(d) | Outcome::Rejected(d) | Outcome::WriteFailed(d) => write!(f, "{}: {d}", self.kind()),
            Outcome::Other(u) => f.write_str(&u.0),
        }
    }
}

impl From<Outcome> for String {
    fn from(o: Outcome) -> String {
        o.to_string()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn names_are_the_stored_strings() {
        // Literals, not as_str(): the stored rows, registrations and
        // jail-check.sh spell these, and a rename must fail here.
        assert_eq!(serde_json::to_string(&Org::Personal).unwrap(), r#""personal""#);
        assert_eq!(serde_json::to_string(&Org::Eversports).unwrap(), r#""eversports""#);
        assert_eq!(serde_json::to_string(&Command::Ingest).unwrap(), r#""ingest""#);
        assert_eq!(serde_json::to_string(&Command::JailCheck).unwrap(), r#""jail-check""#);
        for o in Org::ALL {
            assert_eq!(o.as_str().parse::<Org>().unwrap(), o);
            assert_eq!(serde_json::to_string(&o).unwrap(), format!("{:?}", o.as_str()));
        }
        for c in Command::ALL {
            assert_eq!(c.as_str().parse::<Command>().unwrap(), c);
            assert_eq!(serde_json::to_string(&c).unwrap(), format!("{:?}", c.as_str()));
        }
        assert!("acme".parse::<Org>().is_err() && serde_json::from_str::<Org>(r#""work""#).is_err());
        assert!("jail-chek".parse::<Command>().is_err() && serde_json::from_str::<Command>(r#""re-ingest""#).is_err());
        assert_eq!(Org::of_namespace("m"), Some(Org::Eversports));
        assert_eq!(Org::of_namespace("personal"), Some(Org::Personal));
        assert_eq!(Org::of_namespace("archive"), None);
    }

    #[test]
    fn jail_check_script_names_the_command_the_proxy_stops() {
        let script = include_str!("../jail-check.sh");
        let start: Vec<&str> = script.lines().filter(|l| !l.trim_start().starts_with('#') && l.contains("\" start ")).collect();
        assert_eq!(start.len(), 1, "one `wiki start` call: {start:?}");
        assert!(start[0].contains("--org personal --command jail-check"), "{}", start[0]);
        // The usage record it checks afterwards.
        assert!(script.contains(r#"'.org == "personal" and .charged_tokens == 0"#));
        assert_eq!((Command::JailCheck.as_str(), Org::Personal.as_str()), ("jail-check", "personal"));
    }

    #[test]
    fn run_ids_validate_on_every_path_in() {
        assert!(RunId::try_from("r1").is_ok() && RunId::try_from("a".repeat(22).as_str()).is_ok());
        for bad in ["", "a-b", "../x", "R1", &"a".repeat(23)] {
            assert!(RunId::try_from(bad).is_err(), "{bad}");
            assert!(serde_json::from_str::<RunId>(&format!("{bad:?}")).is_err(), "{bad}");
        }
        assert_eq!(serde_json::to_string(&RunId::try_from("mx3k9a").unwrap()).unwrap(), r#""mx3k9a""#);
    }

    #[test]
    fn outcomes_round_trip_the_stored_rows() {
        // Taken from ~/sync/wiki/meta/usage/personal.jsonl, nested colons included.
        for s in [
            "ok",
            "run failed: no result: No such file or directory (os error 2)",
            r#"rejected: "tools/nix.md": inline code `nix flake update` looks like a command"#,
            "starter: Connection refused (os error 111)",
            "write failed: pages/personal/x.md: not a regular file",
            "something: else",
        ] {
            let o: Outcome = serde_json::from_str(&serde_json::to_string(s).unwrap()).unwrap();
            assert_eq!(serde_json::to_string(&o).unwrap(), serde_json::to_string(s).unwrap(), "{s}");
        }
        // Each stored kind reads back as its own variant, not as Other: the
        // retry and `wiki usage` act on the variant.
        let variant = |s: &str| std::mem::discriminant(&Outcome::from(s.to_string()));
        let d = Printable::new("d");
        for (s, want) in [
            ("starter: d", Outcome::Starter(d.clone())),
            ("run failed: d", Outcome::RunFailed(d.clone())),
            ("rejected: d", Outcome::Rejected(d.clone())),
            ("write failed: d", Outcome::WriteFailed(d.clone())),
        ] {
            assert_eq!(variant(s), std::mem::discriminant(&want), "{s}");
            assert_eq!(want.to_string(), s);
        }
        let o = Outcome::from("run failed: no result: x".to_string());
        assert_eq!((o.kind(), o.is_ok()), ("run failed", false));
        assert!(matches!(Outcome::from("rejected: a: b".to_string()), Outcome::Rejected(d) if d.as_str() == "a: b"));
        let other = Outcome::from("something: else".to_string());
        assert_eq!((other.kind(), other.is_ok()), ("something", false));
        assert!(Outcome::from("ok".to_string()).is_ok() && !Outcome::from("ok: x".to_string()).is_ok());
    }

    #[test]
    fn details_are_printable_when_made_and_when_read() {
        let o = Outcome::Rejected(Printable::new("a\u{1b}[31m\u{202e}b"));
        assert_eq!(o.to_string(), "rejected: a?[31m?b");
        let read: Outcome = serde_json::from_str(r#""weird: \u001b]52;c;x\u0007""#).unwrap();
        assert!(!read.to_string().contains('\u{1b}') && !read.to_string().contains('\u{7}'), "{read}");
    }
}
