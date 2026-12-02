//! A read-only SQLite file reader for the few tables the OS package
//! databases need (`rpmdb.sqlite`, the Nix `db.sqlite`, the winget
//! `installed.db`). It reads table b-trees from the file bytes and never
//! opens the file with a library, never runs SQL and never follows anything
//! outside the byte slice it is given.
//!
//! Limits: UTF-8 databases only, ordinary rowid tables only. The write-ahead
//! log is not read (the caller warns when one exists). Every loop is bounded
//! by the page count, the depth limit or the row limit.
use std::collections::HashSet;

const MAX_DEPTH: usize = 24;
/// Largest record this reader assembles (a header blob of one package).
const MAX_PAYLOAD: usize = 32 * 1024 * 1024;

#[derive(Debug, Clone, PartialEq)]
pub enum Value {
    Null,
    Int(i64),
    Real(f64),
    Text(String),
    Blob(Vec<u8>),
}

impl Value {
    pub fn text(&self) -> Option<&str> {
        match self {
            Value::Text(s) => Some(s),
            _ => None,
        }
    }
    pub fn blob(&self) -> Option<&[u8]> {
        match self {
            Value::Blob(b) => Some(b),
            _ => None,
        }
    }
}

/// A table found in `sqlite_master`.
#[derive(Debug, Clone)]
pub struct Table {
    root: u32,
    pub columns: Vec<String>,
    /// Index of the `INTEGER PRIMARY KEY` column; its record value is NULL
    /// and the rowid stands in for it.
    alias: Option<usize>,
}

impl Table {
    pub fn col(&self, name: &str) -> Option<usize> {
        self.columns
            .iter()
            .position(|c| c.eq_ignore_ascii_case(name))
    }
}

pub struct Db<'a> {
    data: &'a [u8],
    page_size: usize,
    usable: usize,
    pages: usize,
    /// The header says the database uses a write-ahead log.
    pub wal: bool,
}

fn be16(b: &[u8], at: usize) -> Option<usize> {
    Some(usize::from(u16::from_be_bytes(
        b.get(at..at + 2)?.try_into().ok()?,
    )))
}
fn be32(b: &[u8], at: usize) -> Option<u32> {
    Some(u32::from_be_bytes(b.get(at..at + 4)?.try_into().ok()?))
}

/// A SQLite varint at `at`: value and length.
fn varint(b: &[u8], at: usize) -> Option<(u64, usize)> {
    let mut v: u64 = 0;
    for i in 0..9 {
        let byte = *b.get(at + i)?;
        if i == 8 {
            return Some(((v << 8) | u64::from(byte), 9));
        }
        v = (v << 7) | u64::from(byte & 0x7f);
        if byte & 0x80 == 0 {
            return Some((v, i + 1));
        }
    }
    None
}

fn signed(bytes: &[u8]) -> i64 {
    let mut v: i64 = if bytes.first().is_some_and(|b| b & 0x80 != 0) {
        -1
    } else {
        0
    };
    for b in bytes {
        v = (v << 8) | i64::from(*b);
    }
    v
}

/// Decodes one record into values.
fn decode_record(p: &[u8]) -> Result<Vec<Value>, String> {
    let bad = || "malformed record".to_owned();
    let (hlen, n) = varint(p, 0).ok_or_else(bad)?;
    let hlen = usize::try_from(hlen).map_err(|_| bad())?;
    if hlen > p.len() || hlen < n {
        return Err(bad());
    }
    let mut types = Vec::new();
    let mut at = n;
    while at < hlen {
        let (t, l) = varint(p, at).ok_or_else(bad)?;
        types.push(t);
        at += l;
        if types.len() > 4096 {
            return Err(bad());
        }
    }
    let mut off = hlen;
    let mut out = Vec::with_capacity(types.len());
    for t in types {
        let size = match t {
            0 | 8 | 9 => 0,
            1 => 1,
            2 => 2,
            3 => 3,
            4 => 4,
            5 => 6,
            6 | 7 => 8,
            10 | 11 => return Err(bad()),
            n => usize::try_from((n - 12) / 2).map_err(|_| bad())?,
        };
        let body = p
            .get(off..off.checked_add(size).ok_or_else(bad)?)
            .ok_or_else(bad)?;
        off += size;
        out.push(match t {
            0 => Value::Null,
            8 => Value::Int(0),
            9 => Value::Int(1),
            1..=6 => Value::Int(signed(body)),
            7 => Value::Real(f64::from_bits(u64::from_be_bytes(
                body.try_into().map_err(|_| bad())?,
            ))),
            n if n % 2 == 0 => Value::Blob(body.to_vec()),
            _ => Value::Text(String::from_utf8_lossy(body).into_owned()),
        });
    }
    Ok(out)
}

fn unquote_ident(s: &str) -> String {
    s.trim()
        .trim_matches(|c| matches!(c, '"' | '`' | '[' | ']' | '\''))
        .to_owned()
}

/// Column names (and the rowid alias) from a `CREATE TABLE` statement.
fn parse_columns(sql: &str) -> (Vec<String>, Option<usize>) {
    let (Some(open), Some(close)) = (sql.find('('), sql.rfind(')')) else {
        return (Vec::new(), None);
    };
    if close <= open {
        return (Vec::new(), None);
    }
    let body = &sql[open + 1..close];
    let mut defs = Vec::new();
    let (mut depth, mut start) = (0usize, 0usize);
    for (i, c) in body.char_indices() {
        match c {
            '(' => depth += 1,
            ')' => depth = depth.saturating_sub(1),
            ',' if depth == 0 => {
                defs.push(&body[start..i]);
                start = i + 1;
            }
            _ => {}
        }
    }
    defs.push(&body[start..]);
    let mut cols = Vec::new();
    let mut alias = None;
    for d in defs {
        let d = d.trim();
        let first = d.split_whitespace().next().unwrap_or("");
        let up = first.to_ascii_uppercase();
        if matches!(
            up.as_str(),
            "PRIMARY" | "UNIQUE" | "CONSTRAINT" | "FOREIGN" | "CHECK"
        ) {
            continue;
        }
        let upper = d.to_ascii_uppercase();
        if upper.contains("INTEGER PRIMARY KEY") && !upper.contains("DESC") {
            alias = Some(cols.len());
        }
        cols.push(unquote_ident(first));
    }
    (cols, alias)
}

impl<'a> Db<'a> {
    /// # Errors
    /// A message when the bytes are not a supported SQLite database.
    pub fn open(data: &'a [u8]) -> Result<Db<'a>, String> {
        if data.get(..16) != Some(b"SQLite format 3\0") {
            return Err("not a SQLite database".to_owned());
        }
        let raw = be16(data, 16).ok_or("short header")?;
        let page_size = if raw == 1 { 65536 } else { raw };
        if !(512..=65536).contains(&page_size) || !page_size.is_power_of_two() {
            return Err("invalid SQLite page size".to_owned());
        }
        let reserved = usize::from(*data.get(20).ok_or("short header")?);
        let usable = page_size - reserved;
        if usable < 480 {
            return Err("invalid SQLite reserved space".to_owned());
        }
        if data.get(56..60) != Some(&[0, 0, 0, 1]) {
            return Err("only UTF-8 SQLite databases are supported".to_owned());
        }
        let pages = data.len() / page_size;
        if pages == 0 {
            return Err("truncated SQLite database".to_owned());
        }
        Ok(Db {
            data,
            page_size,
            usable,
            pages,
            wal: data.get(18) == Some(&2),
        })
    }

    fn page(&self, n: u32) -> Result<&'a [u8], String> {
        let n = usize::try_from(n).map_err(|_| "bad page".to_owned())?;
        if n == 0 || n > self.pages {
            return Err(format!("page {n} is outside the file"));
        }
        let start = (n - 1) * self.page_size;
        Ok(&self.data[start..start + self.page_size])
    }

    /// The `sqlite_master` entry of table `name`.
    ///
    /// # Errors
    /// A message when the table is missing or not a plain rowid table.
    pub fn table(&self, name: &str) -> Result<Table, String> {
        let master = Table {
            root: 1,
            columns: Vec::new(),
            alias: None,
        };
        let mut found = None;
        self.walk(&master, 100_000, &mut |_, row| {
            if row.first().and_then(Value::text) == Some("table")
                && row.get(1).and_then(Value::text) == Some(name)
            {
                let root = match row.get(3) {
                    Some(Value::Int(r)) => u32::try_from(*r).unwrap_or(0),
                    _ => 0,
                };
                let sql = row.get(4).and_then(Value::text).unwrap_or("").to_owned();
                found = Some((root, sql));
                return false;
            }
            true
        })?;
        let (root, sql) = found.ok_or_else(|| format!("no table {name:?}"))?;
        if root == 0 || sql.to_ascii_uppercase().contains("WITHOUT ROWID") {
            return Err(format!("table {name:?} is not a rowid table"));
        }
        let (columns, alias) = parse_columns(&sql);
        Ok(Table {
            root,
            columns,
            alias,
        })
    }

    /// Calls `f(rowid, columns)` for the rows of `table` in rowid order, at
    /// most `max_rows` of them; `f` returns `false` to stop.
    ///
    /// # Errors
    /// A message for a damaged b-tree.
    pub fn rows(
        &self,
        table: &Table,
        max_rows: usize,
        f: &mut dyn FnMut(i64, &[Value]) -> bool,
    ) -> Result<(), String> {
        self.walk(table, max_rows, &mut |rowid, row| {
            if let Some(a) = table.alias {
                let mut r = row.to_vec();
                if a < r.len() {
                    r[a] = Value::Int(rowid);
                }
                return f(rowid, &r);
            }
            f(rowid, row)
        })
    }

    fn walk(
        &self,
        table: &Table,
        max_rows: usize,
        f: &mut dyn FnMut(i64, &[Value]) -> bool,
    ) -> Result<(), String> {
        let mut seen = HashSet::new();
        let mut count = 0usize;
        self.walk_page(table.root, 0, &mut seen, &mut count, max_rows, f)
            .map(|_| ())
    }

    /// Returns `Ok(false)` when the visitor stopped the walk.
    fn walk_page(
        &self,
        n: u32,
        depth: usize,
        seen: &mut HashSet<u32>,
        count: &mut usize,
        max_rows: usize,
        f: &mut dyn FnMut(i64, &[Value]) -> bool,
    ) -> Result<bool, String> {
        if depth > MAX_DEPTH {
            return Err("b-tree is too deep".to_owned());
        }
        if !seen.insert(n) {
            return Err("b-tree loops".to_owned());
        }
        let page = self.page(n)?;
        let base = if n == 1 { 100 } else { 0 };
        let kind = *page.get(base).ok_or("short page")?;
        let cells = be16(page, base + 3).ok_or("short page")?;
        match kind {
            13 => {
                let ptrs = base + 8;
                for i in 0..cells {
                    if *count >= max_rows {
                        return Ok(false);
                    }
                    let off = be16(page, ptrs + 2 * i).ok_or("short page")?;
                    let (rowid, payload) = self.leaf_cell(page, off)?;
                    *count += 1;
                    let row = decode_record(&payload)?;
                    if !f(rowid, &row) {
                        return Ok(false);
                    }
                }
                Ok(true)
            }
            5 => {
                let ptrs = base + 12;
                for i in 0..cells {
                    let off = be16(page, ptrs + 2 * i).ok_or("short page")?;
                    let child = be32(page, off).ok_or("short page")?;
                    if !self.walk_page(child, depth + 1, seen, count, max_rows, f)? {
                        return Ok(false);
                    }
                }
                let right = be32(page, base + 8).ok_or("short page")?;
                self.walk_page(right, depth + 1, seen, count, max_rows, f)
            }
            k => Err(format!("unexpected b-tree page type {k}")),
        }
    }

    /// Rowid and complete payload of a table leaf cell, following overflow pages.
    fn leaf_cell(&self, page: &[u8], off: usize) -> Result<(i64, Vec<u8>), String> {
        let bad = || "malformed cell".to_owned();
        let (plen, a) = varint(page, off).ok_or_else(bad)?;
        let (rowid, b) = varint(page, off + a).ok_or_else(bad)?;
        let plen = usize::try_from(plen).map_err(|_| bad())?;
        if plen > MAX_PAYLOAD || plen > self.data.len() {
            return Err("record is larger than the file".to_owned());
        }
        let start = off + a + b;
        let u = self.usable;
        let max_local = u - 35;
        let local = if plen <= max_local {
            plen
        } else {
            let min_local = (u - 12) * 32 / 255 - 23;
            let k = min_local + (plen - min_local) % (u - 4);
            if k <= max_local { k } else { min_local }
        };
        let mut payload = page.get(start..start + local).ok_or_else(bad)?.to_vec();
        if plen > local {
            let mut next = be32(page, start + local).ok_or_else(bad)?;
            let mut hops = 0usize;
            while payload.len() < plen {
                hops += 1;
                if hops > plen / (u - 4) + 2 {
                    return Err("overflow chain is too long".to_owned());
                }
                let p = self.page(next)?;
                let take = (plen - payload.len()).min(u - 4);
                payload.extend_from_slice(p.get(4..4 + take).ok_or_else(bad)?);
                next = be32(p, 0).ok_or_else(bad)?;
            }
        }
        let rowid = i64::from_be_bytes(rowid.to_be_bytes());
        Ok((rowid, payload))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn varints() {
        assert_eq!(varint(&[0x05], 0), Some((5, 1)));
        assert_eq!(varint(&[0x81, 0x00], 0), Some((128, 2)));
        assert_eq!(varint(&[0x81], 0), None);
    }

    #[test]
    fn column_lists() {
        let (c, a) = parse_columns(
            "CREATE TABLE Packages (hnum INTEGER PRIMARY KEY AUTOINCREMENT, blob BLOB NOT NULL, UNIQUE (hnum, blob))",
        );
        assert_eq!(c, ["hnum", "blob"]);
        assert_eq!(a, Some(0));
        let (c, a) = parse_columns("CREATE TABLE t(\"a\" TEXT, b NUMERIC(10,2))");
        assert_eq!(c, ["a", "b"]);
        assert_eq!(a, None);
    }

    #[test]
    fn rejects_garbage() {
        assert!(Db::open(b"not sqlite").is_err());
        let mut h = b"SQLite format 3\0".to_vec();
        h.extend_from_slice(&[0xff; 100]);
        assert!(Db::open(&h).is_err());
    }
}
