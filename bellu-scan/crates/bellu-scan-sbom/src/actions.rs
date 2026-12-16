//! GitHub Actions `uses:` references in workflows and composite actions
//! (Req 11.13). A line reader: it needs only the `uses:` key, so templating
//! (`${{ }}`) and YAML anchors cannot break it.
use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::text_of;

/// `v1`, `v1.2.3`, `1.2`: a release tag.
fn is_tag(r: &str) -> bool {
    let r = r.strip_prefix('v').unwrap_or(r);
    r.starts_with(|c: char| c.is_ascii_digit())
}

fn is_sha(r: &str) -> bool {
    r.len() >= 7 && r.bytes().all(|b| b.is_ascii_hexdigit())
}

/// The tag named in a trailing comment such as `# v4.2.2` or `# tag=v4`.
fn tag_in_comment(c: &str) -> Option<&str> {
    c.trim_start_matches('#')
        .split_whitespace()
        .map(|w| w.trim_start_matches("tag=").trim_matches(['(', ')', ',']))
        .find(|w| {
            is_tag(w)
                && w.chars()
                    .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '_' | '+'))
        })
}

pub fn parse_uses(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    for line in text.lines() {
        let t = line.trim_start().trim_start_matches("- ").trim_start();
        let Some(rest) = t.strip_prefix("uses:") else {
            continue;
        };
        // Split the value from a trailing comment (a `#` after a space).
        let (value, comment) = match rest.find(" #") {
            Some(i) => (&rest[..i], &rest[i + 1..]),
            None => (rest, ""),
        };
        let value = value.trim().trim_matches(['"', '\'']);
        // Local actions, container images and expressions name no repository.
        if value.is_empty()
            || value.starts_with('.')
            || value.starts_with("docker:")
            || value.contains("${{")
        {
            continue;
        }
        let Some((path, mut version)) = value.split_once('@') else {
            continue;
        };
        let mut parts = path.splitn(3, '/');
        let (Some(owner), Some(repo)) = (parts.next(), parts.next()) else {
            continue;
        };
        if owner.is_empty() || repo.is_empty() || version.is_empty() {
            continue;
        }
        // A commit SHA with a version comment: the comment names the release.
        if is_sha(version)
            && let Some(tag) = tag_in_comment(comment)
        {
            version = tag;
        }
        let unpinned = !is_sha(version) && !is_tag(version);
        let mut p = RawPkg::new(
            "github",
            &format!("{owner}/{repo}"),
            version,
            Relationship::Direct,
        )
        .unpinned(unpinned)
        .tag("github-action");
        if let Some(sub) = parts.next() {
            p = p.subpath(sub);
        }
        b.add(p);
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn references() {
        let t = "steps:\n  - uses: actions/checkout@v4\n  - uses: actions/cache/restore@abcdef1234567 # v3.1.0\n  - uses: ./local\n  - uses: docker://alpine:3\n  - uses: o/r/.github/workflows/x.yml@main\n";
        let ctx = ParseCtx {
            path: "ci.yml",
            root: None,
            max_file_size: 1 << 20,
        };
        let p = parse_uses(t.as_bytes(), &ctx).finish("ci.yml");
        let purls: Vec<_> = p.packages.iter().map(|p| p.purl.as_str()).collect();
        assert_eq!(
            purls,
            [
                "pkg:github/actions/checkout@v4",
                "pkg:github/actions/cache@v3.1.0#restore",
                "pkg:github/o/r@main#.github/workflows/x.yml"
            ]
        );
    }
}
