//! Git history source for `--git-history` (Requirements 8.11, 9.5 to 9.7).
//!
//! One `git log -p -U0` subprocess lists, for each commit reachable from
//! `HEAD`, the lines that the commit added. The parser here turns that
//! stream into [`Commit`] headers and per-file [`Change`]s; the Engine scans
//! the added text. A secret that a later commit removed is still found once,
//! at the commit that added it, and a secret that stays is found once at its
//! adding commit, not once per commit.
//!
//! The subprocess is started without a shell and with a clean environment.
//! Repository and user configuration cannot add a hook, an external diff
//! program, a text conversion filter, a signature check, a file system
//! monitor or a lazy network fetch (see [`Repo::command`]). Paths come after
//! `--`.
use std::ffi::OsString;
use std::io::{BufRead, BufReader, Read};
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};

/// Warning code when a shallow clone limits the history (Requirement 9.7).
pub const WARN_HISTORY_INCOMPLETE: &str = "history_incomplete";

/// Most bytes of git's error output that are kept for a message.
const MAX_STDERR: u64 = 16 * 1024;

/// Marks a commit header line. Diff lines always start with `+`, `-`, a
/// space, `\` or a letter, so this byte cannot start any other line.
const HEADER_MARK: u8 = 0x01;

/// A commit that is listed in the stream.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Commit {
    pub id: String,
    pub author: String,
    /// Commit date in strict ISO 8601.
    pub date: String,
}

/// A run of added lines of one file: `start` is the 1-based line number in
/// the file as of that commit.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Hunk {
    pub start: u32,
    pub text: Vec<u8>,
}

/// The added lines of one file in one commit.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Change {
    /// Path relative to the scan Target, with `/` separators.
    pub path: String,
    pub hunks: Vec<Hunk>,
}

/// An opened repository: where `git` is and whether history is cut short.
#[derive(Debug)]
pub struct Repo {
    git: PathBuf,
    dir: PathBuf,
    /// True for a shallow clone (Requirement 9.7).
    pub shallow: bool,
    /// False for a repository without a commit.
    pub has_commits: bool,
}

/// Finds the `git` program in `PATH` (an absolute path, so the child needs
/// no `PATH` of its own to start).
fn find_git() -> Option<PathBuf> {
    let paths = std::env::var_os("PATH")?;
    let name = if cfg!(windows) { "git.exe" } else { "git" };
    std::env::split_paths(&paths)
        .filter(|p| p.is_absolute())
        .map(|p| p.join(name))
        .find(|p| p.is_file())
}

impl Repo {
    /// Opens the repository that holds `target`. The error text is for
    /// standard error; the run exits with code 2 (Requirement 9.6).
    pub fn open(target: &Path) -> Result<Repo, String> {
        let git = find_git().ok_or_else(|| {
            "--git-history needs the `git` program, which was not found in PATH".to_owned()
        })?;
        let mut repo = Repo {
            git,
            dir: target.to_path_buf(),
            shallow: false,
            has_commits: true,
        };
        let inside = repo
            .run(&["rev-parse", "--is-inside-work-tree"])
            .map_err(|e| {
                format!(
                    "--git-history needs a git repository, but {} is not inside one ({e})",
                    target.display()
                )
            })?;
        if inside.trim() != "true" {
            return Err(format!(
                "--git-history needs a git repository, but {} is not inside a work tree",
                target.display()
            ));
        }
        repo.shallow = repo
            .run(&["rev-parse", "--is-shallow-repository"])
            .map(|s| s.trim() == "true")
            .unwrap_or(false);
        repo.has_commits = repo
            .run(&["rev-parse", "--verify", "--quiet", "HEAD^{commit}"])
            .is_ok();
        Ok(repo)
    }

    /// A `git` command with a clean environment and with every repository
    /// or user setting that could run a program or reach the network
    /// switched off.
    fn command(&self) -> Command {
        let mut c = Command::new(&self.git);
        c.env_clear()
            .current_dir(&self.dir)
            // The child needs no PATH: `git` finds its helpers by its own
            // exec path. This one lets it start `git` subprograms anyway.
            .env("PATH", self.git.parent().unwrap_or(Path::new("/usr/bin")))
            .env("LC_ALL", "C")
            .env("GIT_CONFIG_NOSYSTEM", "1")
            .env("GIT_CONFIG_GLOBAL", null_device())
            .env("GIT_TERMINAL_PROMPT", "0")
            .env("GIT_OPTIONAL_LOCKS", "0")
            .env("GIT_NO_LAZY_FETCH", "1")
            .env("GIT_PAGER", "cat")
            .stdin(Stdio::null())
            .args(["--no-pager", "--no-replace-objects"])
            .args([
                "-c",
                "core.fsmonitor=false",
                "-c",
                "core.pager=cat",
                "-c",
                "log.showSignature=false",
                "-c",
                "diff.external=",
                "-c",
                "core.quotePath=true",
            ])
            .arg("-c")
            .arg({
                let mut s = OsString::from("core.hooksPath=");
                s.push(null_device());
                s
            });
        c
    }

    /// Runs `git <args>` to completion and returns standard output.
    fn run(&self, args: &[&str]) -> Result<String, String> {
        let out = self
            .command()
            .args(args)
            .output()
            .map_err(|e| format!("cannot run git: {e}"))?;
        if !out.status.success() {
            return Err(first_line(&String::from_utf8_lossy(&out.stderr)));
        }
        Ok(String::from_utf8_lossy(&out.stdout).into_owned())
    }

    /// Streams every commit reachable from `HEAD` with the lines it added,
    /// restricted to the Target directory.
    pub fn walk(&self, mut on_change: impl FnMut(&Commit, Change)) -> Result<(), String> {
        if !self.has_commits {
            return Ok(());
        }
        let mut child = self
            .command()
            .args([
                "log",
                "--format=%x01%H%x00%an%x00%cI",
                "--encoding=UTF-8",
                "-p",
                "-U0",
                "--inter-hunk-context=0",
                "--full-history",
                "--no-color",
                "--no-ext-diff",
                "--no-textconv",
                "--no-mailmap",
                "--no-show-signature",
                "--ignore-submodules=all",
                "--src-prefix=a/",
                "--dst-prefix=b/",
                "-M",
                "--diff-filter=ACMR",
                "--relative",
                "HEAD",
                "--",
                ".",
            ])
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| format!("cannot run git: {e}"))?;
        let stderr = child.stderr.take();
        let reader = std::thread::spawn(move || {
            let mut text = String::new();
            if let Some(s) = stderr {
                let mut buf = Vec::new();
                let _ = s.take(MAX_STDERR).read_to_end(&mut buf);
                text = String::from_utf8_lossy(&buf).into_owned();
            }
            text
        });
        let parsed = match child.stdout.take() {
            Some(out) => parse(BufReader::new(out), &mut on_change),
            None => Ok(()),
        };
        if parsed.is_err() {
            // Stop git, or it would wait on a full pipe.
            let _ = child.kill();
        }
        let status = child.wait().map_err(|e| format!("git failed: {e}"))?;
        let errors = reader.join().unwrap_or_default();
        parsed?;
        if !status.success() {
            return Err(format!("git log failed: {}", first_line(&errors)));
        }
        Ok(())
    }
}

fn null_device() -> &'static str {
    if cfg!(windows) { "NUL" } else { "/dev/null" }
}

fn first_line(s: &str) -> String {
    let line = s.lines().find(|l| !l.trim().is_empty()).unwrap_or("");
    let line = line.trim();
    if line.is_empty() {
        "no error output".to_owned()
    } else {
        line.chars().take(300).collect()
    }
}

/// Parses the `git log -p -U0` stream described in [`Repo::walk`]. Calls
/// `on_change` for each file of each commit that has added lines, in stream
/// order.
pub fn parse<R: BufRead>(
    mut input: R,
    on_change: &mut impl FnMut(&Commit, Change),
) -> Result<(), String> {
    let mut commit: Option<Commit> = None;
    let mut path: Option<String> = None;
    let mut hunks: Vec<Hunk> = Vec::new();
    let mut line = Vec::new();

    // Reports the file that was being read, if it added anything.
    fn flush(
        commit: &Option<Commit>,
        path: &mut Option<String>,
        hunks: &mut Vec<Hunk>,
        on_change: &mut impl FnMut(&Commit, Change),
    ) {
        let taken = std::mem::take(hunks);
        let p = path.take();
        if let (Some(c), Some(p)) = (commit, p)
            && !taken.is_empty()
        {
            on_change(
                c,
                Change {
                    path: p,
                    hunks: taken,
                },
            );
        }
    }

    loop {
        if !read_line(&mut input, &mut line)? {
            break;
        }
        if line.first() == Some(&HEADER_MARK) {
            flush(&commit, &mut path, &mut hunks, on_change);
            commit = Some(parse_header(&line[1..])?);
        } else if line.starts_with(b"diff --git ") || line.starts_with(b"diff --cc ") {
            flush(&commit, &mut path, &mut hunks, on_change);
        } else if let Some(rest) = line.strip_prefix(b"+++ ") {
            path = parse_path(rest);
        } else if line.starts_with(b"@@ ") {
            let (old, new_start, new) = parse_hunk_header(&line)?;
            let mut added = Vec::new();
            let (mut old_left, mut new_left) = (old, new);
            while old_left > 0 || new_left > 0 {
                if !read_line(&mut input, &mut line)? {
                    return Err("git log output ended inside a hunk".to_owned());
                }
                match line.first() {
                    Some(b'+') if new_left > 0 => {
                        new_left -= 1;
                        added.extend_from_slice(&line[1..]);
                        added.push(b'\n');
                    }
                    Some(b'-') if old_left > 0 => old_left -= 1,
                    Some(b' ') if old_left > 0 && new_left > 0 => {
                        old_left -= 1;
                        new_left -= 1;
                    }
                    Some(b'\\') => {}
                    _ => return Err("unexpected line inside a hunk of git log output".to_owned()),
                }
            }
            if !added.is_empty() {
                hunks.push(Hunk {
                    start: new_start,
                    text: added,
                });
            }
        }
    }
    flush(&commit, &mut path, &mut hunks, on_change);
    Ok(())
}

/// Reads one line without its `\n`. False at the end of input.
fn read_line<R: BufRead>(input: &mut R, line: &mut Vec<u8>) -> Result<bool, String> {
    line.clear();
    let n = input
        .read_until(b'\n', line)
        .map_err(|e| format!("cannot read git output: {e}"))?;
    if line.last() == Some(&b'\n') {
        line.pop();
    }
    Ok(n > 0)
}

fn parse_header(rest: &[u8]) -> Result<Commit, String> {
    let text = String::from_utf8_lossy(rest);
    let mut parts = text.splitn(3, '\0');
    let (Some(id), Some(author), Some(date)) = (parts.next(), parts.next(), parts.next()) else {
        return Err("malformed commit header in git log output".to_owned());
    };
    let id_ok = matches!(id.len(), 40 | 64) && id.bytes().all(|b| b.is_ascii_hexdigit());
    if !id_ok {
        return Err("malformed commit ID in git log output".to_owned());
    }
    Ok(Commit {
        id: id.to_ascii_lowercase(),
        author: author.to_owned(),
        date: date.to_owned(),
    })
}

/// The path of a `+++ b/<path>` line, or `None` for `/dev/null` or a name
/// without the `b/` prefix.
fn parse_path(rest: &[u8]) -> Option<String> {
    let rest = rest.strip_suffix(b"\t").unwrap_or(rest);
    let bytes = if rest.first() == Some(&b'"') {
        unquote(rest)?
    } else {
        rest.to_vec()
    };
    let text = String::from_utf8_lossy(&bytes);
    text.strip_prefix("b/").map(str::to_owned)
}

/// Undoes git's C-style quoting of a path (`"a\tb"`, `"\303\251"`).
fn unquote(quoted: &[u8]) -> Option<Vec<u8>> {
    let inner = quoted.strip_prefix(b"\"")?.strip_suffix(b"\"")?;
    let mut out = Vec::with_capacity(inner.len());
    let mut i = 0;
    while i < inner.len() {
        let b = inner[i];
        i += 1;
        if b != b'\\' {
            out.push(b);
            continue;
        }
        let e = *inner.get(i)?;
        i += 1;
        out.push(match e {
            b'a' => 7,
            b'b' => 8,
            b'f' => 12,
            b'n' => b'\n',
            b'r' => b'\r',
            b't' => b'\t',
            b'v' => 11,
            b'"' | b'\\' => e,
            b'0'..=b'3' => {
                let d2 = *inner.get(i)?;
                let d3 = *inner.get(i + 1)?;
                i += 2;
                let oct = |d: u8| (b'0'..=b'7').contains(&d).then(|| d - b'0');
                (e - b'0') << 6 | oct(d2)? << 3 | oct(d3)?
            }
            _ => return None,
        });
    }
    Some(out)
}

/// `@@ -a[,b] +c[,d] @@` gives (b, c, d); a missing count is 1.
fn parse_hunk_header(line: &[u8]) -> Result<(u32, u32, u32), String> {
    let bad = || "malformed hunk header in git log output".to_owned();
    let text = std::str::from_utf8(line).map_err(|_| bad())?;
    let mut it = text.split(' ');
    let (Some("@@"), Some(old), Some(new)) = (it.next(), it.next(), it.next()) else {
        return Err(bad());
    };
    let span = |s: &str, sign: char| -> Result<(u32, u32), String> {
        let s = s.strip_prefix(sign).ok_or_else(bad)?;
        let (a, b) = s.split_once(',').unwrap_or((s, "1"));
        Ok((a.parse().map_err(|_| bad())?, b.parse().map_err(|_| bad())?))
    };
    let (_, old_count) = span(old, '-')?;
    let (new_start, new_count) = span(new, '+')?;
    // A pure deletion reports the line before the gap; nothing is added.
    Ok((old_count, new_start.max(1), new_count))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn collect(stream: &str) -> Vec<(Commit, Change)> {
        let mut out = Vec::new();
        parse(stream.as_bytes(), &mut |c, ch| {
            out.push((c.clone(), ch));
        })
        .unwrap();
        out
    }

    const ID: &str = "0123456789abcdef0123456789abcdef01234567";

    #[test]
    fn parses_added_lines_with_line_numbers() {
        let s = format!(
            "\x01{ID}\0Ann Lee\02024-05-06T07:08:09+00:00\n\ndiff --git a/x.env b/x.env\nnew file mode 100644\n--- /dev/null\n+++ b/x.env\n@@ -0,0 +1,2 @@\n+A=1\n+B=2\n\ndiff --git a/y b/y\n--- a/y\n+++ b/y\n@@ -3 +3 @@\n-old\n+new\n\\ No newline at end of file\n@@ -9,2 +9,0 @@\n-gone\n-gone\n"
        );
        let got = collect(&s);
        assert_eq!(got.len(), 2);
        assert_eq!(got[0].0.author, "Ann Lee");
        assert_eq!(got[0].1.path, "x.env");
        assert_eq!(got[0].1.hunks[0].start, 1);
        assert_eq!(got[0].1.hunks[0].text, b"A=1\nB=2\n");
        assert_eq!(got[1].1.hunks.len(), 1);
        assert_eq!(got[1].1.hunks[0].start, 3);
        assert_eq!(got[1].1.hunks[0].text, b"new\n");
    }

    #[test]
    fn plus_plus_plus_inside_a_hunk_is_content() {
        let s = format!(
            "\x01{ID}\0a\0d\n\ndiff --git a/f b/f\n--- /dev/null\n+++ b/f\n@@ -0,0 +1,2 @@\n+++ b/evil\n+x\n"
        );
        let got = collect(&s);
        assert_eq!(got[0].1.path, "f");
        assert_eq!(got[0].1.hunks[0].text, b"++ b/evil\nx\n");
    }

    #[test]
    fn quoted_paths_are_decoded_and_deletions_are_ignored() {
        let s = format!(
            "\x01{ID}\0a\0d\n\ndiff --git \"a/t\\303\\251 x\" \"b/t\\303\\251 x\"\n--- /dev/null\n+++ \"b/t\\303\\251 x\"\n@@ -0,0 +1 @@\n+k\ndiff --git a/del b/del\n--- a/del\n+++ /dev/null\n@@ -1 +0,0 @@\n-k\n"
        );
        let got = collect(&s);
        assert_eq!(got.len(), 1);
        assert_eq!(got[0].1.path, "té x");
    }

    #[test]
    fn rejects_malformed_streams() {
        let bad_id = "\x01nothex\0a\0d\n";
        assert!(parse(bad_id.as_bytes(), &mut |_, _| {}).is_err());
        let cut = format!("\x01{ID}\0a\0d\n\ndiff --git a/f b/f\n+++ b/f\n@@ -0,0 +1,3 @@\n+x\n");
        assert!(parse(cut.as_bytes(), &mut |_, _| {}).is_err());
    }
}
