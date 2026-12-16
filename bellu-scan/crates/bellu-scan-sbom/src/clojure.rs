//! Clojure: Leiningen `project.clj` and `deps.edn` (Req 11.15). Both are
//! read with a small EDN reader; nothing is evaluated. Artifacts are Maven
//! packages (`group:artifact`). In `project.clj`, `(def x "1.0")` strings and
//! `:managed-dependencies` supply versions written as `~x` or left out.
use std::collections::HashMap;

use bellu_scan_finding::Relationship;

use crate::model::{Builder, ParseCtx, RawPkg};
use crate::util::text_of;

const ECO: &str = "maven";
const MAX_DEPTH: usize = 64;

#[derive(Debug, Clone, PartialEq)]
enum Form {
    List(Vec<Form>),
    Vector(Vec<Form>),
    Map(Vec<Form>),
    Str(String),
    Sym(String),
    Kw(String),
    /// A list, vector or map that the text ends in the middle of.
    Cut(Vec<Form>),
    /// `~form`
    Unquote(Box<Form>),
    Other,
}

struct Reader<'a> {
    b: &'a [u8],
    s: &'a str,
    i: usize,
    error: Option<String>,
    /// Nesting of `#_` discards being skipped.
    discards: usize,
}

impl<'a> Reader<'a> {
    fn new(s: &'a str) -> Reader<'a> {
        Reader {
            b: s.as_bytes(),
            s,
            i: 0,
            error: None,
            discards: 0,
        }
    }

    fn skip_space(&mut self) {
        while let Some(&c) = self.b.get(self.i) {
            if c.is_ascii_whitespace() || c == b',' {
                self.i += 1;
            } else if c == b';' {
                while self.i < self.b.len() && self.b[self.i] != b'\n' {
                    self.i += 1;
                }
            } else if c == b'#' && self.b.get(self.i + 1) == Some(&b'_') {
                // `#_form` reads the next form and drops it.
                self.i += 2;
                self.discards += 1;
                if self.discards > MAX_DEPTH {
                    self.fail("nesting is deeper than 64 levels");
                    self.i = self.b.len();
                } else {
                    self.read(0);
                }
                self.discards -= 1;
            } else {
                break;
            }
        }
    }

    fn fail(&mut self, msg: &str) {
        if self.error.is_none() {
            self.error = Some(msg.to_owned());
        }
    }

    /// The next form, or `None` at the end of the text.
    fn read(&mut self, depth: usize) -> Option<Form> {
        self.skip_space();
        let c = *self.b.get(self.i)?;
        if depth > MAX_DEPTH {
            self.fail("nesting is deeper than 64 levels");
            self.i = self.b.len();
            return Some(Form::Other);
        }
        match c {
            b'(' => Some(Self::wrap(self.seq(b')', depth), Form::List)),
            b'[' => Some(Self::wrap(self.seq(b']', depth), Form::Vector)),
            b'{' => Some(Self::wrap(self.seq(b'}', depth), Form::Map)),
            b')' | b']' | b'}' => {
                self.i += 1;
                self.fail("unbalanced closing bracket");
                Some(Form::Other)
            }
            b'"' => Some(self.string()),
            b'~' => {
                self.i += 1;
                if self.b.get(self.i) == Some(&b'@') {
                    self.i += 1;
                }
                Some(Form::Unquote(Box::new(self.read(depth + 1)?)))
            }
            b'^' => {
                // Metadata: read and drop it, the form after it is the value.
                self.i += 1;
                self.read(depth + 1)?;
                self.read(depth + 1)
            }
            b'\'' | b'`' | b'@' => {
                self.i += 1;
                self.read(depth + 1)
            }
            b'#' => {
                self.i += 1;
                match self.b.get(self.i) {
                    Some(b'{') => {
                        self.read(depth + 1);
                        Some(Form::Other)
                    }
                    Some(b'(') => Some(Self::wrap(self.seq(b')', depth), Form::List)),
                    Some(b'"') => {
                        self.string();
                        Some(Form::Other)
                    }
                    Some(b'\'') => {
                        self.i += 1;
                        self.read(depth + 1)
                    }
                    _ => Some(self.atom()),
                }
            }
            _ => Some(self.atom()),
        }
    }

    fn wrap(seq: (Vec<Form>, bool), make: fn(Vec<Form>) -> Form) -> Form {
        if seq.1 { make(seq.0) } else { Form::Cut(seq.0) }
    }

    /// The forms up to the closing bracket and whether it was found.
    fn seq(&mut self, close: u8, depth: usize) -> (Vec<Form>, bool) {
        self.i += 1;
        let mut out = Vec::new();
        loop {
            self.skip_space();
            match self.b.get(self.i) {
                None => {
                    self.fail("unterminated form");
                    return (out, false);
                }
                Some(&c) if c == close => {
                    self.i += 1;
                    return (out, true);
                }
                Some(b')' | b']' | b'}') => {
                    self.i += 1;
                    self.fail("mismatched closing bracket");
                    return (out, false);
                }
                Some(_) => match self.read(depth + 1) {
                    Some(f) => out.push(f),
                    None => {
                        self.fail("unterminated form");
                        return (out, false);
                    }
                },
            }
        }
    }

    fn string(&mut self) -> Form {
        self.i += 1;
        let mut out = String::new();
        while let Some(&c) = self.b.get(self.i) {
            match c {
                b'"' => {
                    self.i += 1;
                    return Form::Str(out);
                }
                b'\\' if self.i + 1 < self.b.len() => {
                    out.push(match self.b[self.i + 1] {
                        b'n' => '\n',
                        b't' => '\t',
                        other => char::from(other),
                    });
                    self.i += 2;
                }
                _ => {
                    let ch = self.s[self.i..].chars().next().unwrap_or(' ');
                    out.push(ch);
                    self.i += ch.len_utf8();
                }
            }
        }
        self.fail("unterminated string");
        Form::Other
    }

    fn atom(&mut self) -> Form {
        let start = self.i;
        while let Some(&c) = self.b.get(self.i) {
            if c.is_ascii_whitespace()
                || matches!(
                    c,
                    b',' | b'(' | b')' | b'[' | b']' | b'{' | b'}' | b'"' | b';'
                )
            {
                break;
            }
            self.i += self.s[self.i..].chars().next().map_or(1, char::len_utf8);
        }
        if self.i == start {
            self.i += 1;
            return Form::Other;
        }
        let t = &self.s[start..self.i];
        match t.strip_prefix(':') {
            Some(k) => Form::Kw(k.to_owned()),
            None if t.starts_with(|c: char| c.is_ascii_digit()) => Form::Other,
            None => Form::Sym(t.to_owned()),
        }
    }
}

fn read_all(text: &str) -> (Vec<Form>, Option<String>) {
    let mut r = Reader::new(text);
    let mut out = Vec::new();
    while let Some(f) = r.read(0) {
        out.push(f);
    }
    (out, r.error)
}

fn children(f: &Form) -> &[Form] {
    match f {
        Form::List(v) | Form::Vector(v) | Form::Map(v) | Form::Cut(v) => v,
        _ => &[],
    }
}

/// `[k v k v]` pairs of a map or of the options after a `defproject` name.
fn pairs(items: &[Form]) -> Vec<(&str, &Form)> {
    let mut out = Vec::new();
    let mut i = 0;
    while i + 1 < items.len() {
        if let Form::Kw(k) = &items[i] {
            out.push((k.as_str(), &items[i + 1]));
            i += 2;
        } else {
            i += 1;
        }
    }
    out
}

/// `group/artifact` or a bare name (group = artifact) as a Maven name.
fn maven_name(coord: &str) -> Option<String> {
    let (g, a) = coord.split_once('/').unwrap_or((coord, coord));
    (!g.is_empty() && !a.is_empty()).then(|| format!("{g}:{a}"))
}

fn exact_version(v: &str) -> bool {
    v.starts_with(|c: char| c.is_ascii_digit())
        && v.chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '+' | '_'))
}

struct Ctx<'a> {
    defs: HashMap<String, String>,
    managed: HashMap<String, String>,
    b: &'a mut Builder,
}

impl Ctx<'_> {
    /// One Leiningen dependency vector.
    fn lein_dep(&mut self, dep: &Form, dev_profile: bool) {
        let Form::Vector(items) = dep else { return };
        let coord = match items.first() {
            Some(Form::Sym(s) | Form::Str(s)) => s.as_str(),
            _ => return,
        };
        let Some(name) = maven_name(coord) else {
            return;
        };
        let mut version = match items.get(1) {
            Some(Form::Str(v)) => Some(v.clone()),
            Some(Form::Unquote(inner)) => match &**inner {
                Form::Sym(s) => self.defs.get(s).cloned(),
                _ => None,
            },
            _ => None,
        };
        if version.is_none() {
            version = self.managed.get(&name).cloned();
        }
        let Some(version) = version else {
            self.b
                .warn(format!("dependency {coord} has no resolvable version"));
            return;
        };
        let scope_test = pairs(&items[1..])
            .iter()
            .any(|(k, v)| *k == "scope" && matches!(v, Form::Str(s) if s == "test"));
        let exact = exact_version(&version);
        self.b.add(
            RawPkg::new(ECO, &name, &version, Relationship::Direct)
                .unpinned(!exact)
                .dev(dev_profile || scope_test),
        );
    }
}

pub fn parse_project_clj(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let (forms, err) = read_all(&text);
    if let Some(e) = err {
        b.fail(e);
    }
    let mut defs: HashMap<String, String> = HashMap::new();
    let mut project: Option<&[Form]> = None;
    for f in &forms {
        let (Form::List(items) | Form::Cut(items)) = f else {
            continue;
        };
        match items.first() {
            Some(Form::Sym(s)) if s == "def" => {
                // `(def name "value")` or `(def name "docstring" "value")`
                if let (Some(Form::Sym(n)), Some(Form::Str(v))) =
                    (items.get(1), items.last().filter(|_| items.len() >= 3))
                {
                    defs.insert(n.clone(), v.clone());
                }
            }
            Some(Form::Sym(s)) if s == "defproject" => {
                project = Some(items);
                break;
            }
            _ => {}
        }
    }
    let Some(items) = project else {
        if b.error.is_none() {
            b.fail("no `defproject` form");
        }
        return b;
    };
    let opts = pairs(items.get(3..).unwrap_or(&[]));
    let opt = |name: &str| opts.iter().find(|(k, _)| *k == name).map(|(_, v)| *v);
    let mut ctx = Ctx {
        defs,
        managed: HashMap::new(),
        b: &mut b,
    };
    for dep in opt("managed-dependencies").map(children).unwrap_or(&[]) {
        if let Form::Vector(v) = dep
            && let (Some(Form::Sym(c) | Form::Str(c)), Some(ver)) = (v.first(), v.get(1))
            && let Some(name) = maven_name(c)
        {
            let version = match ver {
                Form::Str(s) => Some(s.clone()),
                Form::Unquote(i) => match &**i {
                    Form::Sym(s) => ctx.defs.get(s).cloned(),
                    _ => None,
                },
                _ => None,
            };
            if let Some(version) = version {
                ctx.managed.insert(name, version);
            }
        }
    }
    for dep in opt("dependencies").map(children).unwrap_or(&[]) {
        ctx.lein_dep(dep, false);
    }
    // Profiles that apply by default: development and test dependencies are
    // `dev`, `provided` ones are not.
    if let Some(Form::Map(profiles) | Form::Cut(profiles)) = opt("profiles") {
        for (name, body) in pairs(profiles) {
            let dev = match name {
                "dev" | "test" => true,
                "provided" => false,
                _ => continue,
            };
            // A profile is a map, or a vector of profile names and maps.
            let maps: Vec<&Form> = match body {
                Form::Vector(v) => v.iter().collect(),
                other => vec![other],
            };
            for m in maps {
                if let Form::Map(kv) | Form::Cut(kv) = m
                    && let Some((_, deps)) =
                        pairs(kv).into_iter().find(|(k, _)| *k == "dependencies")
                {
                    for dep in children(deps) {
                        ctx.lein_dep(dep, dev);
                    }
                }
            }
        }
    }
    b
}

pub fn parse_deps_edn(content: &[u8], _ctx: &ParseCtx<'_>) -> Builder {
    let text = text_of(content);
    let mut b = Builder::new();
    let (forms, err) = read_all(&text);
    if let Some(e) = err {
        b.fail(e);
    }
    let Some(Form::Map(root) | Form::Cut(root)) = forms.first() else {
        if b.error.is_none() {
            b.fail("no top-level map");
        }
        return b;
    };
    let mut add_map = |m: &Form, dev: bool| {
        let items = children(m);
        let mut i = 0;
        while i + 1 < items.len() {
            if let (Form::Sym(coord), Form::Map(spec)) = (&items[i], &items[i + 1]) {
                let version = pairs(spec)
                    .into_iter()
                    .find(|(k, _)| *k == "mvn/version")
                    .and_then(|(_, v)| match v {
                        Form::Str(s) => Some(s.clone()),
                        _ => None,
                    });
                // Git and local dependencies are not Maven packages.
                if let (Some(version), Some(name)) = (version, maven_name(coord)) {
                    let exact = exact_version(&version);
                    b.add(
                        RawPkg::new(ECO, &name, &version, Relationship::Direct)
                            .unpinned(!exact)
                            .dev(dev),
                    );
                }
            }
            i += 2;
        }
    };
    let top = pairs(root);
    if let Some((_, m)) = top.iter().find(|(k, _)| *k == "deps") {
        add_map(m, false);
    }
    if let Some((_, Form::Map(aliases) | Form::Cut(aliases))) =
        top.iter().find(|(k, _)| *k == "aliases")
    {
        for (_, alias) in pairs(aliases) {
            for (k, m) in pairs(children(alias)) {
                if matches!(k, "extra-deps" | "replace-deps" | "override-deps") {
                    add_map(m, true);
                }
            }
        }
    }
    b
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reader_skips_comments_metadata_and_discards() {
        let (forms, err) = read_all("; c\n#_(ignored) ^:private x [1 \"a\\\"b\"] #\"re\" ~y");
        assert_eq!(err, None);
        assert_eq!(forms[0], Form::Sym("x".into()));
        assert_eq!(
            forms[1],
            Form::Vector(vec![Form::Other, Form::Str("a\"b".into())])
        );
        assert_eq!(forms[2], Form::Other);
        assert_eq!(forms[3], Form::Unquote(Box::new(Form::Sym("y".into()))));
    }

    #[test]
    fn names() {
        assert_eq!(
            maven_name("org.clojure/clojure"),
            Some("org.clojure:clojure".into())
        );
        assert_eq!(maven_name("nrepl"), Some("nrepl:nrepl".into()));
        assert_eq!(maven_name("/x"), None);
    }
}
