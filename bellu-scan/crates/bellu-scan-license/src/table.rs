//! The SPDX license and exception id lists (SPDX License List data, CC0-1.0),
//! kept in `data/` and read at first use. Lookups ignore case and return the
//! canonical spelling.
use std::collections::HashMap;
use std::sync::OnceLock;

type Table = HashMap<String, (&'static str, bool)>;

fn parse(text: &'static str) -> Table {
    text.lines()
        .filter(|l| !l.starts_with('#') && !l.trim().is_empty())
        .filter_map(|l| {
            let mut it = l.split_whitespace();
            let id = it.next()?;
            let deprecated = it.next() == Some("1");
            Some((id.to_ascii_lowercase(), (id, deprecated)))
        })
        .collect()
}

fn licenses() -> &'static Table {
    static T: OnceLock<Table> = OnceLock::new();
    T.get_or_init(|| parse(include_str!("../data/licenses.txt")))
}

fn exceptions() -> &'static Table {
    static T: OnceLock<Table> = OnceLock::new();
    T.get_or_init(|| parse(include_str!("../data/exceptions.txt")))
}

/// The canonical spelling of an SPDX license id and whether the list marks it
/// deprecated. Case is ignored.
pub fn license_id(s: &str) -> Option<(&'static str, bool)> {
    licenses().get(&s.to_ascii_lowercase()).copied()
}

/// The canonical spelling of an SPDX license exception id.
pub fn exception_id(s: &str) -> Option<&'static str> {
    exceptions().get(&s.to_ascii_lowercase()).map(|(id, _)| *id)
}

/// Whether `s` is an SPDX license id written exactly as the list spells it.
pub fn is_license_id(s: &str) -> bool {
    license_id(s).is_some_and(|(id, _)| id == s)
}

/// The id with deprecated GPL-family spellings replaced: `GPL-2.0` becomes
/// `GPL-2.0-only` and `GPL-2.0+` becomes `GPL-2.0-or-later`. Other ids are
/// returned as the list spells them.
pub fn canonical_license_id(s: &str) -> Option<&'static str> {
    let (id, deprecated) = license_id(s)?;
    if !deprecated {
        return Some(id);
    }
    let replacement = match id.strip_suffix('+') {
        Some(base) => format!("{base}-or-later"),
        None => format!("{id}-only"),
    };
    Some(license_id(&replacement).map_or(id, |(r, _)| r))
}
