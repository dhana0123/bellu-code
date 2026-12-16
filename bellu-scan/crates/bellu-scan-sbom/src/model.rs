//! What a parser returns: packages, edges and an optional error together
//! (Req 11.8, 12.3).
use std::collections::{HashMap, HashSet};
use std::path::Path;

use bellu_scan_finding::{Dependency, Package, RelPath, Relationship};

use crate::cpe;
use crate::purl::Purl;

/// Inputs every parser gets.
#[derive(Debug, Clone, Copy)]
pub struct ParseCtx<'a> {
    /// Target-relative `/` path of the file being parsed.
    pub path: &'a str,
    /// Target root for sibling files (`package.json`, `go.sum`, `-r` files).
    /// `None` disables every sibling read.
    pub root: Option<&'a Path>,
    /// Size limit for sibling reads (Req 11.10).
    pub max_file_size: u64,
}

/// A package as a parser sees it, before purl and CPE are attached.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RawPkg {
    /// `name@version`, the identity inside one file.
    pub id: String,
    /// Purl type (`npm`, `pypi`, ...).
    pub eco: &'static str,
    pub name: String,
    pub version: String,
    pub rel: Relationship,
    pub unpinned: bool,
    pub dev: bool,
    pub licenses: Vec<String>,
    /// Extra purl qualifiers (`vcs_url`, `repository_url`).
    pub qualifiers: Vec<(&'static str, String)>,
    /// Purl subpath (`#path` of a GitHub Action in a monorepo).
    pub subpath: Option<String>,
    /// Extra tags (`terraform-provider`, `ml-model`).
    pub tags: Vec<&'static str>,
}

impl RawPkg {
    pub fn new(eco: &'static str, name: &str, version: &str, rel: Relationship) -> RawPkg {
        RawPkg {
            id: format!("{name}@{version}"),
            eco,
            name: name.to_owned(),
            version: version.to_owned(),
            rel,
            unpinned: false,
            dev: false,
            licenses: Vec::new(),
            qualifiers: Vec::new(),
            subpath: None,
            tags: Vec::new(),
        }
    }

    #[must_use]
    pub fn unpinned(mut self, yes: bool) -> RawPkg {
        self.unpinned = yes;
        self
    }

    #[must_use]
    pub fn dev(mut self, yes: bool) -> RawPkg {
        self.dev = yes;
        self
    }

    #[must_use]
    pub fn qualifier(mut self, key: &'static str, value: &str) -> RawPkg {
        if !value.is_empty() {
            self.qualifiers.push((key, value.to_owned()));
        }
        self
    }

    #[must_use]
    pub fn subpath(mut self, sub: &str) -> RawPkg {
        if !sub.is_empty() {
            self.subpath = Some(sub.to_owned());
        }
        self
    }

    #[must_use]
    pub fn tag(mut self, t: &'static str) -> RawPkg {
        self.tags.push(t);
        self
    }

    #[must_use]
    pub fn licenses(mut self, l: Vec<String>) -> RawPkg {
        self.licenses = l;
        self
    }
}

fn rel_rank(r: Relationship) -> u8 {
    match r {
        Relationship::Direct => 2,
        Relationship::Transitive => 1,
        Relationship::Unknown => 0,
    }
}

/// Collects the result of one parse. Packages with the same id merge:
/// `dev` is the AND of the sightings and a direct sighting wins (common SCA convention).
#[derive(Debug, Default)]
pub struct Builder {
    order: Vec<String>,
    map: HashMap<String, RawPkg>,
    edges: Vec<(String, String)>,
    /// First parse error; packages added before it are kept.
    pub error: Option<String>,
    /// Non-fatal problems (broken link, escaping include).
    pub warnings: Vec<String>,
}

impl Builder {
    pub fn new() -> Builder {
        Builder::default()
    }

    pub fn add(&mut self, p: RawPkg) {
        match self.map.get_mut(&p.id) {
            Some(old) => {
                old.dev = old.dev && p.dev;
                if rel_rank(p.rel) > rel_rank(old.rel) {
                    old.rel = p.rel;
                }
                for l in p.licenses {
                    if !old.licenses.contains(&l) {
                        old.licenses.push(l);
                    }
                }
            }
            None => {
                self.order.push(p.id.clone());
                self.map.insert(p.id.clone(), p);
            }
        }
    }

    pub fn has(&self, id: &str) -> bool {
        self.map.contains_key(id)
    }

    pub fn get(&self, id: &str) -> Option<&RawPkg> {
        self.map.get(id)
    }

    pub fn get_mut(&mut self, id: &str) -> Option<&mut RawPkg> {
        self.map.get_mut(id)
    }

    pub fn edge(&mut self, from: &str, to: &str) {
        if from != to {
            self.edges.push((from.to_owned(), to.to_owned()));
        }
    }

    /// Records the first error only.
    pub fn fail(&mut self, msg: impl Into<String>) {
        if self.error.is_none() {
            self.error = Some(msg.into());
        }
    }

    pub fn warn(&mut self, msg: impl Into<String>) {
        self.warnings.push(msg.into());
    }

    pub fn ids(&self) -> &[String] {
        &self.order
    }

    /// Absorbs the packages, edges and warnings of another builder.
    pub fn absorb(&mut self, other: Builder) {
        for id in &other.order {
            if let Some(p) = other.map.get(id) {
                self.add(p.clone());
            }
        }
        self.edges.extend(other.edges);
        self.warnings.extend(other.warnings);
        if let Some(e) = other.error {
            self.fail(e);
        }
    }

    /// Marks every package that production roots cannot reach as dev.
    /// Packages already marked dev stay dev.
    pub fn mark_dev_unreachable(&mut self, prod_roots: &[String]) {
        let mut adj: HashMap<&str, Vec<&str>> = HashMap::new();
        for (a, b) in &self.edges {
            adj.entry(a.as_str()).or_default().push(b.as_str());
        }
        let mut seen: HashSet<String> = HashSet::new();
        let mut stack: Vec<String> = prod_roots.to_vec();
        while let Some(n) = stack.pop() {
            if !seen.insert(n.clone()) {
                continue;
            }
            if let Some(next) = adj.get(n.as_str()) {
                stack.extend(next.iter().map(|s| (*s).to_owned()));
            }
        }
        for (id, p) in &mut self.map {
            if !seen.contains(id) {
                p.dev = true;
            }
        }
    }

    /// Finishes into public packages (purl, CPE, tags) and purl edges.
    pub fn finish(self, path: &str) -> Parsed {
        let source = RelPath::parse(path).ok();
        let mut packages = Vec::new();
        let mut id_to_purl: HashMap<String, String> = HashMap::new();
        let mut seen_purls: HashSet<String> = HashSet::new();
        for id in &self.order {
            let Some(p) = self.map.get(id) else { continue };
            let Some(mut purl) = Purl::new(p.eco, &p.name, Some(&p.version)) else {
                continue;
            };
            for (k, v) in &p.qualifiers {
                purl = purl.with_qualifier(k, v);
            }
            if let Some(sp) = &p.subpath {
                purl = purl.with_subpath(sp);
            }
            let purl_s = purl.to_string();
            id_to_purl.insert(id.clone(), purl_s.clone());
            if !seen_purls.insert(purl_s.clone()) {
                continue;
            }
            let Some(source_file) = source.clone() else {
                continue;
            };
            let mut tags = Vec::new();
            if p.dev {
                tags.push("dev".to_owned());
            }
            if p.unpinned {
                tags.push("unpinned".to_owned());
            }
            tags.extend(p.tags.iter().map(|t| (*t).to_owned()));
            tags.sort();
            tags.dedup();
            let cpe = if p.unpinned {
                None
            } else {
                cpe::cpe_for(p.eco, &purl.full_name(), &p.version)
            };
            packages.push(Package {
                name: purl.full_name(),
                version: p.version.clone(),
                ecosystem: p.eco.to_owned(),
                purl: purl_s,
                cpe,
                relationship: p.rel,
                source_file,
                licenses: p.licenses.clone(),
                tags,
            });
        }
        let mut deps = Vec::new();
        let mut seen_edges: HashSet<(String, String)> = HashSet::new();
        for (a, b) in &self.edges {
            if let (Some(pa), Some(pb)) = (id_to_purl.get(a), id_to_purl.get(b))
                && pa != pb
                && seen_edges.insert((pa.clone(), pb.clone()))
            {
                deps.push(Dependency {
                    from: pa.clone(),
                    to: pb.clone(),
                });
            }
        }
        Parsed {
            packages,
            dependencies: deps,
            error: self.error,
            warnings: self.warnings,
        }
    }
}

/// The public result of parsing one file.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct Parsed {
    pub packages: Vec<Package>,
    pub dependencies: Vec<Dependency>,
    /// Parse error; `packages` holds what was read before it.
    pub error: Option<String>,
    pub warnings: Vec<String>,
}
