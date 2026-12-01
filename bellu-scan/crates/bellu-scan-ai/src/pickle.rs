//! Content-based detection of pickle model files (Req 30.5).
//!
//! The file content decides, not the extension: a pickle stream of protocol
//! 2 to 5, a zip archive with a pickle member (the `torch` zip layout), or
//! either of those inside a zlib or gzip wrapper. Nothing is unpickled.
//!
//! `imports` then walks the opcodes with a small simulated stack to learn
//! which module attributes the stream imports (`GLOBAL`, `INST`,
//! `STACK_GLOBAL`, also through the memo) and whether a call opcode
//! (`REDUCE`, `NEWOBJ`, `NEWOBJ_EX`, `OBJ`, `INST`) used them. Each import is
//! classified as dangerous, expected or unrecognised. "No dangerous import
//! found" is never a claim that the file is safe: the walk is bounded and a
//! stream it cannot follow stops it with a reason.
use std::collections::HashMap;

use miniz_oxide::inflate::{decompress_to_vec_with_limit, decompress_to_vec_zlib_with_limit};

/// Bytes read from the start of an oversized file.
pub(crate) const PREFIX_BYTES: usize = 64 * 1024;
/// Most bytes inflated from a wrapper when looking for the stream start.
const INFLATE_LIMIT: usize = 4096;
/// Zip members listed before giving up.
const MAX_MEMBERS: usize = 4096;

/// How a pickle was recognised.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum PickleKind {
    /// A raw pickle stream of this protocol.
    Stream(u8),
    /// A zip archive with a member whose name ends in `.pkl`.
    Zip,
    /// A pickle inside a zlib or gzip wrapper.
    Wrapped(u8),
}

impl PickleKind {
    pub(crate) fn describe(&self) -> String {
        match self {
            PickleKind::Stream(p) => format!("pickle stream, protocol {p}"),
            PickleKind::Zip => "zip archive with a pickle member".to_owned(),
            PickleKind::Wrapped(p) => format!("compressed pickle stream, protocol {p}"),
        }
    }
}

/// Opcodes that can follow the protocol header in a real stream.
fn plausible_first(op: u8) -> bool {
    matches!(
        op,
        b'}' | b']' | b')' | b'(' | b'c' | 0x95 | 0x8c | b'N' | b'X' | b'K' | b'M' | b'J' | 0x80
    )
}

fn stream_protocol(b: &[u8], complete: bool) -> Option<u8> {
    if b.len() < 3 || b[0] != 0x80 || !(2..=5).contains(&b[1]) || !plausible_first(b[2]) {
        return None;
    }
    // A whole file must end with the STOP opcode; a prefix cannot be checked.
    if complete && b.last() != Some(&b'.') {
        return None;
    }
    Some(b[1])
}

fn zip_with_pickle(b: &[u8]) -> bool {
    if !b.starts_with(b"PK\x03\x04") {
        return false;
    }
    let mut i = 0;
    let mut seen = 0;
    while let Some(p) = find(b, b"PK\x03\x04", i) {
        seen += 1;
        if seen > MAX_MEMBERS || p + 30 > b.len() {
            return false;
        }
        let name_len = usize::from(u16::from_le_bytes([b[p + 26], b[p + 27]]));
        let extra_len = usize::from(u16::from_le_bytes([b[p + 28], b[p + 29]]));
        let Some(name) = b.get(p + 30..p + 30 + name_len) else {
            return false;
        };
        if name.ends_with(b".pkl") {
            return true;
        }
        i = p + 30 + name_len + extra_len;
        // Members are stored, so the next header follows the data; scan on.
        if i >= b.len() {
            return false;
        }
    }
    false
}

fn find(hay: &[u8], needle: &[u8], from: usize) -> Option<usize> {
    hay.get(from..)?
        .windows(needle.len())
        .position(|w| w == needle)
        .map(|p| p + from)
}

fn inflate_head(b: &[u8], limit: usize) -> Option<Vec<u8>> {
    let take = |r: Result<Vec<u8>, miniz_oxide::inflate::DecompressError>| match r {
        Ok(v) => Some(v),
        // Past the limit is the normal case; the partial output is enough.
        Err(e) if !e.output.is_empty() => Some(e.output),
        Err(_) => None,
    };
    if b.starts_with(&[0x1f, 0x8b]) && b.len() > 18 && b[2] == 8 {
        let flags = b[3];
        let mut pos = 10;
        if flags & 4 != 0 {
            let n = usize::from(u16::from_le_bytes([*b.get(pos)?, *b.get(pos + 1)?]));
            pos += 2 + n;
        }
        for bit in [8u8, 16] {
            if flags & bit != 0 {
                pos += b.get(pos..)?.iter().position(|c| *c == 0)? + 1;
            }
        }
        if flags & 2 != 0 {
            pos += 2;
        }
        return take(decompress_to_vec_with_limit(b.get(pos..)?, limit));
    }
    if b.len() > 2 && b[0] == 0x78 && matches!(b[1], 0x01 | 0x5e | 0x9c | 0xda) {
        return take(decompress_to_vec_zlib_with_limit(b, limit));
    }
    None
}

/// Sniffs `bytes`. `complete` is true when they are the whole file;
/// `unwrap_ok` allows looking inside a zlib or gzip wrapper (only done for
/// names that model libraries use, to keep random binaries out).
pub(crate) fn sniff(bytes: &[u8], complete: bool, unwrap_ok: bool) -> Option<PickleKind> {
    if let Some(p) = stream_protocol(bytes, complete) {
        return Some(PickleKind::Stream(p));
    }
    if zip_with_pickle(bytes) {
        return Some(PickleKind::Zip);
    }
    if unwrap_ok {
        let inner = inflate_head(bytes, INFLATE_LIMIT)?;
        // The inflated head is never the whole stream.
        return stream_protocol(&inner, false).map(PickleKind::Wrapped);
    }
    None
}

// ---- opcode walk ----

/// Bytes of a pickle stream the walk reads from a wrapper or archive member.
const WALK_BYTES: usize = 4 * 1024 * 1024;
const MAX_OPS: usize = 500_000;
const MAX_STACK: usize = 20_000;
const MAX_MEMO: usize = 20_000;
const MAX_IMPORTS: usize = 256;

/// How an import is judged.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub(crate) enum Class {
    /// Part of the usual layout of a saved model.
    Expected,
    /// Not in either list.
    Unrecognised,
    /// Runs commands, loads code, reaches the network or the file system,
    /// or unpickles again.
    Dangerous,
}

/// One imported module attribute.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Import {
    pub module: String,
    pub name: String,
    /// A call opcode used it.
    pub called: bool,
    pub class: Class,
}

impl Import {
    pub(crate) fn path(&self) -> String {
        format!("{}.{}", self.module, self.name)
    }
}

/// What the walk learned.
#[derive(Debug, Default, PartialEq, Eq)]
pub(crate) struct Walk {
    pub imports: Vec<Import>,
    /// The walk ended before `STOP`, with the reason.
    pub stopped: Option<&'static str>,
}

const DANGEROUS_MODULES: &[&str] = &[
    "os",
    "posix",
    "nt",
    "subprocess",
    "sys",
    "pty",
    "popen2",
    "commands",
    "socket",
    "shutil",
    "importlib",
    "runpy",
    "webbrowser",
    "urllib",
    "urllib2",
    "http",
    "httplib",
    "requests",
    "ftplib",
    "smtplib",
    "telnetlib",
    "ctypes",
    "multiprocessing",
    "asyncio",
    "pickle",
    "_pickle",
    "cpickle",
    "dill",
    "cloudpickle",
    "marshal",
    "shelve",
    "code",
    "codeop",
    "timeit",
    "pdb",
    "platform",
    "signal",
    "_thread",
    "builtins",
    "__builtin__",
    "inspect",
    "bdb",
    "zipimport",
    "pkgutil",
    "imp",
    "pip",
    "setuptools",
    "distutils",
    "torch.hub",
    "torch.jit",
    "torch.utils.bottleneck",
    "numpy.testing",
    "numpy.f2py",
    "pandas.io",
    "joblib",
    "huggingface_hub",
    "paramiko",
    "xmlrpc",
    "socketserver",
    "ssl",
    "select",
    "mmap",
];

/// Names in `builtins` that are safe to see in a model (type objects).
const SAFE_BUILTINS: &[&str] = &[
    "set",
    "frozenset",
    "dict",
    "list",
    "tuple",
    "int",
    "float",
    "complex",
    "bool",
    "bytes",
    "bytearray",
    "str",
    "slice",
    "range",
    "object",
    "type",
    "len",
    "isinstance",
];

const EXPECTED_MODULES: &[&str] = &[
    "collections",
    "_collections",
    "datetime",
    "decimal",
    "fractions",
    "copyreg",
    "copy_reg",
    "_codecs",
    "codecs",
    "array",
    "uuid",
    "enum",
    "numpy.core.multiarray",
    "numpy._core.multiarray",
    "numpy",
    "torch._utils",
    "torch._tensor",
    "torch.nn.parameter",
    "torch.nn.modules",
    "torch.storage",
    "torch.serialization",
    "torch._C",
    "torch.nn.utils.rnn",
    "torch.optim",
    "torch.nn",
    "torch",
    "sklearn",
    "scipy",
    "pandas.core",
    "xgboost",
    "lightgbm",
    "transformers",
    "tokenizers",
    "safetensors",
    "typing",
    "dataclasses",
    "argparse",
];

fn under(module: &str, set: &[&str]) -> bool {
    let m = module.to_lowercase();
    set.iter()
        .any(|d| m == *d || m.starts_with(&format!("{d}.")))
}

/// Classifies `module.name`.
pub(crate) fn classify(module: &str, name: &str) -> Class {
    let m = module.to_lowercase();
    if matches!(m.as_str(), "builtins" | "__builtin__") {
        return if SAFE_BUILTINS.contains(&name) {
            Class::Expected
        } else {
            Class::Dangerous
        };
    }
    // `functools.partial`, `operator.attrgetter` and similar are not code
    // runners by themselves, but they are how a stream hides one.
    if m == "torch.jit" || m.starts_with("torch.jit.") {
        return Class::Dangerous;
    }
    if under(&m, DANGEROUS_MODULES) {
        return Class::Dangerous;
    }
    let lname = name.to_lowercase();
    if matches!(
        lname.as_str(),
        "system"
            | "popen"
            | "eval"
            | "exec"
            | "execfile"
            | "run"
            | "call"
            | "check_output"
            | "check_call"
            | "spawn"
            | "getoutput"
            | "load_module"
            | "import_module"
            | "__import__"
    ) {
        return Class::Dangerous;
    }
    if under(&m, EXPECTED_MODULES) {
        return Class::Expected;
    }
    Class::Unrecognised
}

/// A value on the simulated stack: only strings and imports matter.
#[derive(Clone)]
enum Item {
    Str(String),
    Global(usize),
    Mark,
    Other,
}

struct Machine {
    stack: Vec<Item>,
    memo: HashMap<u64, Item>,
    next_memo: u64,
    imports: Vec<Import>,
    ops: usize,
}

type Step = Result<bool, &'static str>;

impl Machine {
    fn pop(&mut self) -> Result<Item, &'static str> {
        self.stack.pop().ok_or("stack underflow")
    }
    fn push(&mut self, i: Item) -> Result<(), &'static str> {
        if self.stack.len() >= MAX_STACK {
            return Err("stack limit");
        }
        self.stack.push(i);
        Ok(())
    }
    /// Pops down to and including the nearest mark; returns the popped items.
    fn pop_mark(&mut self) -> Result<Vec<Item>, &'static str> {
        let at = self
            .stack
            .iter()
            .rposition(|i| matches!(i, Item::Mark))
            .ok_or("no mark")?;
        let mut v = self.stack.split_off(at);
        v.remove(0);
        Ok(v)
    }
    fn import(&mut self, module: String, name: String) -> Result<Item, &'static str> {
        if let Some(i) = self
            .imports
            .iter()
            .position(|x| x.module == module && x.name == name)
        {
            return Ok(Item::Global(i));
        }
        if self.imports.len() >= MAX_IMPORTS {
            return Err("import limit");
        }
        let class = classify(&module, &name);
        self.imports.push(Import {
            module,
            name,
            called: false,
            class,
        });
        Ok(Item::Global(self.imports.len() - 1))
    }
    fn call(&mut self, callee: &Item) {
        if let Item::Global(i) = callee
            && let Some(x) = self.imports.get_mut(*i)
        {
            x.called = true;
        }
    }
    fn memoize(&mut self, key: u64) -> Result<(), &'static str> {
        if self.memo.len() >= MAX_MEMO {
            return Err("memo limit");
        }
        let top = self.stack.last().cloned().unwrap_or(Item::Other);
        self.memo.insert(key, top);
        Ok(())
    }
}

struct Reader<'a> {
    b: &'a [u8],
    at: usize,
}

impl<'a> Reader<'a> {
    fn take(&mut self, n: usize) -> Result<&'a [u8], &'static str> {
        let end = self.at.checked_add(n).ok_or("truncated")?;
        let s = self.b.get(self.at..end).ok_or("truncated")?;
        self.at = end;
        Ok(s)
    }
    fn le(&mut self, n: usize) -> Result<u64, &'static str> {
        let s = self.take(n)?;
        Ok(s.iter().rev().fold(0u64, |a, b| (a << 8) | u64::from(*b)))
    }
    fn line(&mut self) -> Result<&'a [u8], &'static str> {
        let rest = self.b.get(self.at..).ok_or("truncated")?;
        let n = rest.iter().position(|c| *c == b'\n').ok_or("truncated")?;
        self.at += n + 1;
        Ok(&rest[..n])
    }
    fn sized(&mut self, len_bytes: usize) -> Result<&'a [u8], &'static str> {
        let n = usize::try_from(self.le(len_bytes)?).map_err(|_| "truncated")?;
        self.take(n)
    }
}

fn text(b: &[u8]) -> String {
    String::from_utf8_lossy(b).trim().to_owned()
}

fn step(m: &mut Machine, r: &mut Reader<'_>, op: u8) -> Step {
    match op {
        b'.' => return Ok(true),
        0x80 => {
            r.take(1)?;
        }
        0x95 => {
            r.take(8)?;
        }
        b'(' => m.push(Item::Mark)?,
        b'0' => {
            m.pop()?;
        }
        b'1' => {
            m.pop_mark()?;
        }
        b'2' => {
            let t = m.stack.last().cloned().ok_or("stack underflow")?;
            m.push(t)?;
        }
        // Constants with a text argument line.
        b'F' | b'I' | b'L' | b'S' | b'V' | b'P' => {
            let l = r.line()?;
            let item = if matches!(op, b'S' | b'V') {
                Item::Str(text(l).trim_matches(['\'', '"']).to_owned())
            } else {
                Item::Other
            };
            if op == b'P' {
                // Persistent id: nothing is pushed.
            } else {
                m.push(item)?;
            }
        }
        b'J' => {
            r.take(4)?;
            m.push(Item::Other)?;
        }
        b'K' => {
            r.take(1)?;
            m.push(Item::Other)?;
        }
        b'M' => {
            r.take(2)?;
            m.push(Item::Other)?;
        }
        b'G' => {
            r.take(8)?;
            m.push(Item::Other)?;
        }
        0x8a => {
            r.sized(1)?;
            m.push(Item::Other)?;
        }
        0x8b => {
            r.sized(4)?;
            m.push(Item::Other)?;
        }
        b'T' | b'B' => {
            r.sized(4)?;
            m.push(Item::Other)?;
        }
        b'U' | b'C' => {
            r.sized(1)?;
            m.push(Item::Other)?;
        }
        b'X' => {
            let s = text(r.sized(4)?);
            m.push(Item::Str(s))?;
        }
        0x8c => {
            let s = text(r.sized(1)?);
            m.push(Item::Str(s))?;
        }
        0x8d => {
            let s = text(r.sized(8)?);
            m.push(Item::Str(s))?;
        }
        0x8e | 0x96 => {
            r.sized(8)?;
            m.push(Item::Other)?;
        }
        b'N' | 0x88 | 0x89 | b'}' | b']' | b')' | b'd' | b'l' | 0x8f | 0x97 => {
            // `d` and `l` build from a mark.
            if matches!(op, b'd' | b'l') {
                m.pop_mark()?;
            }
            m.push(Item::Other)?;
        }
        0x98 => {}
        b'a' => {
            m.pop()?;
        }
        b'e' | 0x90 | b'u' => {
            m.pop_mark()?;
        }
        b's' => {
            m.pop()?;
            m.pop()?;
        }
        b'b' => {
            m.pop()?;
        }
        b't' | 0x91 => {
            m.pop_mark()?;
            m.push(Item::Other)?;
        }
        0x85 => {
            m.pop()?;
            m.push(Item::Other)?;
        }
        0x86 => {
            m.pop()?;
            m.pop()?;
            m.push(Item::Other)?;
        }
        0x87 => {
            m.pop()?;
            m.pop()?;
            m.pop()?;
            m.push(Item::Other)?;
        }
        b'c' => {
            let module = text(r.line()?);
            let name = text(r.line()?);
            let g = m.import(module, name)?;
            m.push(g)?;
        }
        b'i' => {
            let module = text(r.line()?);
            let name = text(r.line()?);
            let g = m.import(module, name)?;
            m.pop_mark()?;
            m.call(&g);
            m.push(Item::Other)?;
        }
        0x93 => {
            let name = m.pop()?;
            let module = m.pop()?;
            let (Item::Str(module), Item::Str(name)) = (module, name) else {
                // A name built another way: the import cannot be resolved.
                m.push(Item::Other)?;
                return Ok(false);
            };
            let g = m.import(module, name)?;
            m.push(g)?;
        }
        b'o' => {
            let items = m.pop_mark()?;
            if let Some(first) = items.first() {
                m.call(first);
            }
            m.push(Item::Other)?;
        }
        b'R' => {
            m.pop()?;
            let callee = m.pop()?;
            m.call(&callee);
            m.push(Item::Other)?;
        }
        0x81 => {
            m.pop()?;
            let cls = m.pop()?;
            m.call(&cls);
            m.push(Item::Other)?;
        }
        0x92 => {
            m.pop()?;
            m.pop()?;
            let cls = m.pop()?;
            m.call(&cls);
            m.push(Item::Other)?;
        }
        b'p' => {
            let k = text(r.line()?).parse::<u64>().map_err(|_| "bad memo key")?;
            m.memoize(k)?;
        }
        b'q' => {
            let k = r.le(1)?;
            m.memoize(k)?;
        }
        b'r' => {
            let k = r.le(4)?;
            m.memoize(k)?;
        }
        0x94 => {
            let k = m.next_memo;
            m.next_memo += 1;
            m.memoize(k)?;
        }
        b'g' => {
            let k = text(r.line()?).parse::<u64>().map_err(|_| "bad memo key")?;
            let v = m.memo.get(&k).cloned().unwrap_or(Item::Other);
            m.push(v)?;
        }
        b'h' => {
            let k = r.le(1)?;
            let v = m.memo.get(&k).cloned().unwrap_or(Item::Other);
            m.push(v)?;
        }
        b'j' => {
            let k = r.le(4)?;
            let v = m.memo.get(&k).cloned().unwrap_or(Item::Other);
            m.push(v)?;
        }
        0x82 => {
            r.take(1)?;
            m.push(Item::Other)?;
        }
        0x83 => {
            r.take(2)?;
            m.push(Item::Other)?;
        }
        0x84 => {
            r.take(4)?;
            m.push(Item::Other)?;
        }
        b'Q' => {
            m.pop()?;
            m.push(Item::Other)?;
        }
        _ => return Err("unknown opcode"),
    }
    Ok(false)
}

/// Walks the pickle stream in `b`.
fn walk_stream(b: &[u8]) -> Walk {
    let mut m = Machine {
        stack: Vec::new(),
        memo: HashMap::new(),
        next_memo: 0,
        imports: Vec::new(),
        ops: 0,
    };
    let mut r = Reader { b, at: 0 };
    let mut stopped = None;
    loop {
        let Some(op) = b.get(r.at).copied() else {
            stopped = Some("truncated");
            break;
        };
        r.at += 1;
        m.ops += 1;
        if m.ops > MAX_OPS {
            stopped = Some("opcode limit");
            break;
        }
        match step(&mut m, &mut r, op) {
            Ok(true) => break,
            Ok(false) => {}
            Err(why) => {
                stopped = Some(why);
                break;
            }
        }
    }
    Walk {
        imports: m.imports,
        stopped,
    }
}

/// The bytes of the first `.pkl` member of a zip whose members are stored
/// (the layout `torch.save` writes) or deflated.
fn zip_pickle_member(b: &[u8]) -> Option<Vec<u8>> {
    let mut i = 0;
    let mut seen = 0;
    while let Some(p) = find(b, b"PK\x03\x04", i) {
        seen += 1;
        if seen > MAX_MEMBERS || p + 30 > b.len() {
            return None;
        }
        let flags = u16::from_le_bytes([b[p + 6], b[p + 7]]);
        let method = u16::from_le_bytes([b[p + 8], b[p + 9]]);
        let csize = u32::from_le_bytes([b[p + 18], b[p + 19], b[p + 20], b[p + 21]]) as usize;
        let name_len = usize::from(u16::from_le_bytes([b[p + 26], b[p + 27]]));
        let extra_len = usize::from(u16::from_le_bytes([b[p + 28], b[p + 29]]));
        let name = b.get(p + 30..p + 30 + name_len)?;
        let data = p + 30 + name_len + extra_len;
        if name.ends_with(b".pkl") {
            // With a data descriptor the size is unknown here: take what
            // follows, bounded; the stream ends itself at STOP.
            let end = if flags & 8 != 0 || csize == 0 {
                b.len().min(data + WALK_BYTES)
            } else {
                b.len().min(data.saturating_add(csize))
            };
            let body = b.get(data..end)?;
            return match method {
                0 => Some(body.to_vec()),
                8 => match decompress_to_vec_with_limit(body, WALK_BYTES) {
                    Ok(v) => Some(v),
                    Err(e) if !e.output.is_empty() => Some(e.output),
                    Err(_) => None,
                },
                _ => None,
            };
        }
        i = data;
    }
    None
}

/// Lists and classifies what the pickle in `bytes` imports. `kind` is what
/// `sniff` returned for the same bytes.
pub(crate) fn imports(bytes: &[u8], kind: &PickleKind) -> Walk {
    match kind {
        PickleKind::Stream(_) => walk_stream(bytes),
        PickleKind::Zip => match zip_pickle_member(bytes) {
            Some(m) => walk_stream(&m),
            None => Walk {
                imports: Vec::new(),
                stopped: Some("member not readable"),
            },
        },
        PickleKind::Wrapped(_) => match inflate_head(bytes, WALK_BYTES) {
            Some(v) => walk_stream(&v),
            None => Walk {
                imports: Vec::new(),
                stopped: Some("wrapper not readable"),
            },
        },
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn stream(proto: u8) -> Vec<u8> {
        vec![0x80, proto, b'}', b'q', 0, b'.']
    }

    #[test]
    fn raw_streams_are_found_by_content() {
        assert_eq!(sniff(&stream(4), true, false), Some(PickleKind::Stream(4)));
        // A truncated file with the header only is not complete without STOP.
        assert_eq!(sniff(&[0x80, 4, b'}', 1, 2], true, false), None);
        assert_eq!(
            sniff(&[0x80, 4, b'}', 1, 2], false, false),
            Some(PickleKind::Stream(4))
        );
        assert_eq!(sniff(b"plain text file", true, false), None);
        assert_eq!(sniff(&[0x80, 9, b'}', b'.'], true, false), None);
    }

    #[test]
    fn zip_with_pickle_member() {
        let mut z = b"PK\x03\x04".to_vec();
        z.extend_from_slice(&[0; 22]);
        let name = b"archive/data.pkl";
        z.extend_from_slice(&(name.len() as u16).to_le_bytes());
        z.extend_from_slice(&0u16.to_le_bytes());
        z.extend_from_slice(name);
        assert_eq!(sniff(&z, true, false), Some(PickleKind::Zip));
        let mut other = z.clone();
        let n = other.len();
        other[n - 4..].copy_from_slice(b".txt");
        assert_eq!(sniff(&other, true, false), None);
    }

    #[test]
    fn zlib_wrapped_stream() {
        let packed = miniz_oxide::deflate::compress_to_vec_zlib(&stream(2), 6);
        assert_eq!(sniff(&packed, true, true), Some(PickleKind::Wrapped(2)));
        assert_eq!(sniff(&packed, true, false), None);
    }

    /// Protocol 2 stream: `GLOBAL module name`, an empty tuple, `REDUCE`.
    fn reduce_global(module: &str, name: &str) -> Vec<u8> {
        let mut v = vec![0x80, 2, b'c'];
        v.extend_from_slice(format!("{module}\n{name}\n").as_bytes());
        v.extend_from_slice(b")R.");
        v
    }

    #[test]
    fn global_reduce_of_os_system_is_dangerous_and_called() {
        let w = walk_stream(&reduce_global("posix", "system"));
        assert_eq!(w.stopped, None);
        assert_eq!(w.imports.len(), 1);
        assert_eq!(w.imports[0].path(), "posix.system");
        assert!(w.imports[0].called);
        assert_eq!(w.imports[0].class, Class::Dangerous);
    }

    #[test]
    fn stack_global_through_memo_is_resolved() {
        // SHORT_BINUNICODE "subprocess", MEMOIZE, SHORT_BINUNICODE "Popen",
        // MEMOIZE, STACK_GLOBAL, EMPTY_TUPLE, REDUCE, STOP.
        let mut v = vec![0x80, 4, 0x8c, 10];
        v.extend_from_slice(b"subprocess");
        v.extend_from_slice(&[0x94, 0x8c, 5]);
        v.extend_from_slice(b"Popen");
        v.extend_from_slice(&[0x94, 0x93, 0x94, b')', b'R', b'.']);
        let w = walk_stream(&v);
        assert_eq!(w.stopped, None, "{w:?}");
        assert_eq!(w.imports[0].path(), "subprocess.Popen");
        assert!(w.imports[0].called && w.imports[0].class == Class::Dangerous);
    }

    #[test]
    fn builtins_eval_is_dangerous_but_set_is_not() {
        assert_eq!(classify("builtins", "eval"), Class::Dangerous);
        assert_eq!(classify("__builtin__", "exec"), Class::Dangerous);
        assert_eq!(classify("builtins", "set"), Class::Expected);
    }

    #[test]
    fn usual_model_layout_is_expected() {
        assert_eq!(classify("collections", "OrderedDict"), Class::Expected);
        assert_eq!(
            classify("torch._utils", "_rebuild_tensor_v2"),
            Class::Expected
        );
        assert_eq!(
            classify("numpy.core.multiarray", "_reconstruct"),
            Class::Expected
        );
        assert_eq!(classify("mylib.models", "Net"), Class::Unrecognised);
        assert_eq!(classify("os.path", "join"), Class::Dangerous);
    }

    #[test]
    fn truncated_and_unknown_streams_stop_with_a_reason() {
        let w = walk_stream(&[0x80, 2, b'c', b'o', b's', b'\n', b's']);
        assert_eq!(w.stopped, Some("truncated"));
        let w = walk_stream(&[0x80, 2, 0xff]);
        assert_eq!(w.stopped, Some("unknown opcode"));
        // A clean stream with no imports.
        let w = walk_stream(&stream(2));
        assert!(w.imports.is_empty() && w.stopped.is_none());
    }

    #[test]
    fn imports_are_found_inside_a_zlib_wrapper_and_a_zip_member() {
        let raw = reduce_global("os", "system");
        let packed = miniz_oxide::deflate::compress_to_vec_zlib(&raw, 6);
        let w = imports(&packed, &PickleKind::Wrapped(2));
        assert_eq!(w.imports[0].path(), "os.system");
        let mut z = b"PK\x03\x04".to_vec();
        z.extend_from_slice(&[0; 14]);
        z.extend_from_slice(&(raw.len() as u32).to_le_bytes());
        z.extend_from_slice(&(raw.len() as u32).to_le_bytes());
        let name = b"a/data.pkl";
        z.extend_from_slice(&(name.len() as u16).to_le_bytes());
        z.extend_from_slice(&0u16.to_le_bytes());
        z.extend_from_slice(name);
        z.extend_from_slice(&raw);
        let w = imports(&z, &PickleKind::Zip);
        assert_eq!(w.imports[0].path(), "os.system");
    }

    proptest::proptest! {
        /// The walk never panics and never reports more imports than the cap.
        #[test]
        fn walk_is_total_on_arbitrary_bytes(b in proptest::collection::vec(proptest::prelude::any::<u8>(), 0..512)) {
            let w = walk_stream(&b);
            proptest::prop_assert!(w.imports.len() <= MAX_IMPORTS);
        }
    }
}
