//! portage: `var/db/pkg/<category>/<name>-<version>[-r<n>]/PF`. The
//! category is the directory above, `LICENSE` is read from the same
//! directory when present.
use bellu_scan_finding::Relationship;

use super::distro_for;
use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::{read_in_target, text_of};

const ECO: &str = "portage";

/// `python-3.11.6-r1` into (`python`, `3.11.6-r1`).
pub(crate) fn split_pf(pf: &str) -> Option<(&str, String)> {
    let (core, rev) = match pf.rsplit_once("-r") {
        Some((c, r)) if !r.is_empty() && r.bytes().all(|b| b.is_ascii_digit()) => {
            (c, format!("-r{r}"))
        }
        _ => (pf, String::new()),
    };
    let (name, ver) = core.rsplit_once('-')?;
    if name.is_empty() || !ver.starts_with(|c: char| c.is_ascii_digit()) {
        return None;
    }
    Some((name, format!("{ver}{rev}")))
}

pub fn parse_pf(content: &[u8], ctx: &ParseCtx<'_>) -> Builder {
    let mut b = Builder::new();
    let segs: Vec<&str> = ctx.path.split('/').collect();
    let (Some(category), Some(dir_pf)) = (
        segs.len().checked_sub(3).map(|i| segs[i]),
        segs.len().checked_sub(2).map(|i| segs[i]),
    ) else {
        b.fail("portage path has no category");
        return b;
    };
    let text = text_of(content);
    let pf = text
        .lines()
        .next()
        .map(str::trim)
        .filter(|l| !l.is_empty())
        .unwrap_or(dir_pf);
    let Some((name, version)) = split_pf(pf) else {
        b.fail(format!(
            "cannot split the portage name {pf:?} into name and version"
        ));
        return b;
    };
    let distro = distro_for(ctx, &mut b);
    let dir = ctx.path.rsplit_once('/').map_or("", |(d, _)| d);
    let license = match read_in_target(ctx, &format!("{dir}/LICENSE")) {
        Ok(Some(l)) => {
            let t = text_of(&l);
            t.split_whitespace()
                .filter(|w| !matches!(*w, "||" | "(" | ")") && !w.ends_with('?'))
                .map(str::to_owned)
                .collect::<Vec<_>>()
        }
        _ => Vec::new(),
    };
    let mut p = RawPkg::new(
        ECO,
        &format!("{category}/{name}"),
        &version,
        Relationship::Unknown,
    )
    .licenses(license);
    if let Some(d) = &distro {
        p = p.qualifier("distro", d);
    }
    b.add(p);
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn splits_names() {
        assert_eq!(
            split_pf("python-3.11.6-r1"),
            Some(("python", "3.11.6-r1".to_owned()))
        );
        assert_eq!(
            split_pf("gcc-13.2.1_p20240113"),
            Some(("gcc", "13.2.1_p20240113".to_owned()))
        );
        assert_eq!(
            split_pf("libxml2-2.12.4-r2"),
            Some(("libxml2", "2.12.4-r2".to_owned()))
        );
        assert_eq!(
            split_pf("python-exec-2.4.10"),
            Some(("python-exec", "2.4.10".to_owned()))
        );
        assert_eq!(split_pf("noversion"), None);
        assert_eq!(split_pf("foo-bar"), None);
    }
}
