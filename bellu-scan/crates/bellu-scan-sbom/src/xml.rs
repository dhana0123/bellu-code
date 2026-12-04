//! A small tolerant XML reader for `pom.xml`, `*.csproj` and
//! `packages.config`. It builds a tree, ignores namespaces, never resolves
//! external entities and stops at a depth limit. On a syntax error or a
//! truncated file it returns the tree built so far; elements that were still
//! open are marked `closed = false`.

const MAX_DEPTH: usize = 128;

#[derive(Debug, Default, Clone)]
pub struct Node {
    pub name: String,
    pub attrs: Vec<(String, String)>,
    pub text: String,
    pub children: Vec<Node>,
    pub closed: bool,
}

impl Node {
    pub fn child(&self, name: &str) -> Option<&Node> {
        self.children.iter().find(|c| c.name == name)
    }

    pub fn children_named<'a>(&'a self, name: &'a str) -> impl Iterator<Item = &'a Node> {
        self.children.iter().filter(move |c| c.name == name)
    }

    /// Trimmed text of a closed child element.
    pub fn child_text(&self, name: &str) -> Option<String> {
        self.child(name)
            .filter(|c| c.closed)
            .map(|c| c.text.trim().to_owned())
    }

    pub fn attr(&self, name: &str) -> Option<&str> {
        self.attrs
            .iter()
            .find(|(k, _)| k.eq_ignore_ascii_case(name))
            .map(|(_, v)| v.as_str())
    }
}

fn local(name: &str) -> &str {
    name.rsplit(':').next().unwrap_or(name)
}

fn decode_entities(s: &str) -> String {
    if !s.contains('&') {
        return s.to_owned();
    }
    let mut out = String::with_capacity(s.len());
    let mut rest = s;
    while let Some(i) = rest.find('&') {
        out.push_str(&rest[..i]);
        rest = &rest[i..];
        let Some(end) = rest.find(';').filter(|e| *e <= 10) else {
            out.push('&');
            rest = &rest[1..];
            continue;
        };
        let ent = &rest[1..end];
        let rep = match ent {
            "amp" => Some('&'),
            "lt" => Some('<'),
            "gt" => Some('>'),
            "quot" => Some('"'),
            "apos" => Some('\''),
            _ => ent
                .strip_prefix("#x")
                .and_then(|h| u32::from_str_radix(h, 16).ok())
                .or_else(|| ent.strip_prefix('#').and_then(|d| d.parse::<u32>().ok()))
                .and_then(char::from_u32),
        };
        match rep {
            Some(c) => {
                out.push(c);
                rest = &rest[end + 1..];
            }
            None => {
                out.push('&');
                rest = &rest[1..];
            }
        }
    }
    out.push_str(rest);
    out
}

/// Parses `text`. Returns a virtual root whose children are the top-level
/// elements, and the first error if any.
pub fn parse(text: &str) -> (Node, Option<String>) {
    let b = text.as_bytes();
    let mut stack: Vec<Node> = vec![Node {
        closed: true,
        ..Node::default()
    }];
    let mut err: Option<String> = None;
    let mut i = 0;
    let find = |from: usize, pat: &str| text[from..].find(pat).map(|p| from + p);
    'outer: while i < b.len() {
        let Some(lt) = find(i, "<") else {
            push_text(&mut stack, &text[i..]);
            break;
        };
        push_text(&mut stack, &text[i..lt]);
        i = lt;
        let rest = &text[i..];
        if rest.starts_with("<!--") {
            match find(i + 4, "-->") {
                Some(e) => i = e + 3,
                None => {
                    err = Some("unterminated comment".into());
                    break;
                }
            }
        } else if rest.starts_with("<![CDATA[") {
            match find(i + 9, "]]>") {
                Some(e) => {
                    if let Some(top) = stack.last_mut() {
                        top.text.push_str(&text[i + 9..e]);
                    }
                    i = e + 3;
                }
                None => {
                    err = Some("unterminated CDATA".into());
                    break;
                }
            }
        } else if rest.starts_with("<?") {
            match find(i + 2, "?>") {
                Some(e) => i = e + 2,
                None => {
                    err = Some("unterminated processing instruction".into());
                    break;
                }
            }
        } else if rest.starts_with("<!") {
            // DOCTYPE: skip it, including an internal subset. Entities
            // declared there are never expanded.
            let Some(gt) = find(i, ">") else {
                err = Some("unterminated declaration".into());
                break;
            };
            let end = match find(i, "[").filter(|o| *o < gt) {
                Some(open) => find(open, "]>").map(|e| e + 1),
                None => Some(gt),
            };
            match end {
                Some(e) => i = e + 1,
                None => {
                    err = Some("unterminated declaration".into());
                    break;
                }
            }
        } else if rest.starts_with("</") {
            let Some(gt) = find(i, ">") else {
                err = Some("unterminated end tag".into());
                break;
            };
            let name = local(text[i + 2..gt].trim()).to_owned();
            i = gt + 1;
            if stack.len() < 2 {
                err = Some(format!("unexpected end tag </{name}>"));
                break;
            }
            let Some(mut node) = stack.pop() else { break };
            if node.name != name {
                err = Some(format!("end tag </{name}> does not match <{}>", node.name));
                stack.push(node);
                break;
            }
            node.closed = true;
            if let Some(parent) = stack.last_mut() {
                parent.children.push(node);
            }
        } else {
            // Start tag.
            let mut j = i + 1;
            while j < b.len() && !b[j].is_ascii_whitespace() && !matches!(b[j], b'/' | b'>') {
                j += 1;
            }
            let name = local(&text[i + 1..j]).to_owned();
            if name.is_empty() {
                err = Some("empty element name".into());
                break;
            }
            let mut attrs = Vec::new();
            let mut self_closing = false;
            loop {
                while j < b.len() && b[j].is_ascii_whitespace() {
                    j += 1;
                }
                match b.get(j) {
                    None => {
                        err = Some("unexpected end of file in tag".into());
                        break 'outer;
                    }
                    Some(b'>') => {
                        j += 1;
                        break;
                    }
                    Some(b'/') => {
                        if b.get(j + 1) == Some(&b'>') {
                            self_closing = true;
                            j += 2;
                            break;
                        }
                        err = Some("malformed tag".into());
                        break 'outer;
                    }
                    Some(_) => {
                        let ks = j;
                        while j < b.len() && !b[j].is_ascii_whitespace() && b[j] != b'=' {
                            j += 1;
                        }
                        let key = local(&text[ks..j]).to_owned();
                        while j < b.len() && b[j].is_ascii_whitespace() {
                            j += 1;
                        }
                        if b.get(j) != Some(&b'=') {
                            err = Some("attribute without value".into());
                            break 'outer;
                        }
                        j += 1;
                        while j < b.len() && b[j].is_ascii_whitespace() {
                            j += 1;
                        }
                        let Some(&q) = b.get(j).filter(|c| matches!(c, b'"' | b'\'')) else {
                            err = Some("unquoted attribute value".into());
                            break 'outer;
                        };
                        let vs = j + 1;
                        let Some(ve) = text[vs..].find(char::from(q)).map(|p| vs + p) else {
                            err = Some("unterminated attribute value".into());
                            break 'outer;
                        };
                        attrs.push((key, decode_entities(&text[vs..ve])));
                        j = ve + 1;
                    }
                }
            }
            i = j;
            let node = Node {
                name,
                attrs,
                text: String::new(),
                children: Vec::new(),
                closed: self_closing,
            };
            if self_closing {
                if let Some(parent) = stack.last_mut() {
                    parent.children.push(node);
                }
            } else {
                if stack.len() > MAX_DEPTH {
                    err = Some("elements are nested too deeply".into());
                    break;
                }
                stack.push(node);
            }
        }
    }
    if err.is_none() && stack.len() > 1 {
        err = Some("unexpected end of file".into());
    }
    while stack.len() > 1 {
        if let Some(node) = stack.pop()
            && let Some(parent) = stack.last_mut()
        {
            parent.children.push(node);
        }
    }
    let root = stack.pop().unwrap_or_default();
    (root, err)
}

fn push_text(stack: &mut [Node], t: &str) {
    if t.is_empty() {
        return;
    }
    if let Some(top) = stack.last_mut() {
        top.text.push_str(&decode_entities(t));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_attrs_and_text() {
        let (r, e) = parse("<?xml version='1.0'?><a xmlns='x'><b k=\"v&amp;\">t &lt;</b><c/></a>");
        assert!(e.is_none());
        let a = r.child("a").unwrap();
        assert_eq!(a.child("b").unwrap().attr("k"), Some("v&"));
        assert_eq!(a.child_text("b").as_deref(), Some("t <"));
        assert!(a.child("c").is_some());
    }

    #[test]
    fn truncated_keeps_closed_children() {
        let (r, e) = parse("<a><b>1</b><c><d>2");
        assert!(e.is_some());
        let a = r.child("a").unwrap();
        assert!(a.child("b").unwrap().closed);
        assert!(!a.child("c").unwrap().closed);
    }
}
