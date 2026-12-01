//! `cyclonedx-xml`, `spdx-json` and `spdx-tv` writers (Requirement 4.6, 4.7).
//! SPDX JSON is validated against the SPDX 2.3 JSON schema stored in
//! `testdata/schemas/`. No XSD validator is a dependency, so the XML is
//! checked for well-formedness by a small parser here, then for the element
//! order of the CycloneDX 1.6 XSD (`testdata/schemas/bom-1.6.xsd`) and for
//! equality with the JSON document.
use std::path::PathBuf;

use bellu_scan_finding::{Dependency, Package, RelPath, Relationship, Report, Tool};
use bellu_scan_output::{Format, RenderOptions, cyclonedx, cyclonedx_xml, render, spdx};
use serde_json::Value;

fn pkg(name: &str, version: &str, rel: Relationship, lic: &[&str]) -> Package {
    Package {
        name: name.into(),
        version: version.into(),
        ecosystem: "npm".into(),
        purl: format!("pkg:npm/{name}@{version}"),
        cpe: (name == "a").then(|| "cpe:2.3:a:x:a:1.0.0:*:*:*:*:*:*:*".into()),
        relationship: rel,
        source_file: RelPath::parse("package-lock.json").unwrap(),
        licenses: lic.iter().map(|s| s.to_string()).collect(),
        tags: vec![],
    }
}

fn dep(from: &str, to: &str) -> Dependency {
    Dependency {
        from: from.into(),
        to: to.into(),
    }
}

fn report() -> Report {
    let mut r = Report::new(Tool::new("0.1.0", "2025.1.0"), "my <app> & \"co\"");
    r.packages = vec![
        pkg("a", "1.0.0", Relationship::Direct, &["MIT"]),
        pkg(
            "b",
            "2.0.0",
            Relationship::Transitive,
            &["Apache-2.0 OR MIT"],
        ),
        pkg(
            "c",
            "3.0.0",
            Relationship::Transitive,
            &["Some Custom License"],
        ),
        pkg("d", "4.0.0", Relationship::Direct, &[]),
    ];
    r.dependencies = vec![
        dep("pkg:npm/a@1.0.0", "pkg:npm/b@2.0.0"),
        dep("pkg:npm/b@2.0.0", "pkg:npm/c@3.0.0"),
        dep("pkg:npm/a@1.0.0", "pkg:npm/missing@1"),
    ];
    r
}

fn plain(f: Format, r: &Report) -> String {
    render(f, r, &RenderOptions::default()).unwrap()
}

fn schema(name: &str) -> Value {
    let p = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("../../testdata/schemas")
        .join(name);
    serde_json::from_str(&std::fs::read_to_string(p).unwrap()).unwrap()
}

// A small XML reader (elements, attributes, text) that panics when the input
// is not well-formed.

struct El {
    name: String,
    attrs: Vec<(String, String)>,
    kids: Vec<El>,
    text: String,
}

impl El {
    fn attr(&self, k: &str) -> Option<&str> {
        self.attrs
            .iter()
            .find(|(n, _)| n == k)
            .map(|(_, v)| v.as_str())
    }
    fn child(&self, n: &str) -> Option<&El> {
        self.kids.iter().find(|k| k.name == n)
    }
    fn names(&self) -> Vec<&str> {
        self.kids.iter().map(|k| k.name.as_str()).collect()
    }
}

fn unescape(s: &str) -> String {
    let mut out = String::new();
    let mut rest = s;
    while let Some(i) = rest.find('&') {
        out.push_str(&rest[..i]);
        let j = rest[i..].find(';').expect("unterminated entity") + i;
        out.push_str(match &rest[i + 1..j] {
            "amp" => "&",
            "lt" => "<",
            "gt" => ">",
            "quot" => "\"",
            "apos" => "'",
            e => panic!("unknown entity {e}"),
        });
        rest = &rest[j + 1..];
    }
    out.push_str(rest);
    out
}

fn attach(stack: &mut [El], root: &mut Option<El>, el: El) {
    match stack.last_mut() {
        Some(p) => p.kids.push(el),
        None => assert!(root.replace(el).is_none(), "two roots"),
    }
}

fn parse_xml(s: &str) -> El {
    let body = s
        .strip_prefix("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
        .expect("declaration");
    let mut stack: Vec<El> = Vec::new();
    let mut root = None;
    let mut rest = body;
    while !rest.is_empty() {
        if let Some(r) = rest.strip_prefix("</") {
            let end = r.find('>').unwrap();
            let el = stack.pop().expect("unbalanced close");
            assert_eq!(el.name, &r[..end], "mismatched close tag");
            attach(&mut stack, &mut root, el);
            rest = &r[end + 1..];
        } else if let Some(r) = rest.strip_prefix('<') {
            let end = r.find('>').unwrap();
            let inner = &r[..end];
            assert!(!inner.contains('<'), "raw < in tag");
            let (inner, empty) = inner
                .strip_suffix('/')
                .map_or((inner, false), |i| (i, true));
            let (name, mut src) = inner.split_once(' ').unwrap_or((inner, ""));
            let mut attrs = Vec::new();
            while let Some((k, v)) = src.trim_start().split_once("=\"") {
                let q = v.find('"').expect("unterminated attribute");
                assert!(!v[..q].contains('<'), "raw < in attribute");
                attrs.push((k.to_owned(), unescape(&v[..q])));
                src = &v[q + 1..];
            }
            assert!(src.trim().is_empty(), "junk in tag: {src}");
            let el = El {
                name: name.into(),
                attrs,
                kids: vec![],
                text: String::new(),
            };
            if empty {
                attach(&mut stack, &mut root, el);
            } else {
                stack.push(el);
            }
            rest = &r[end + 1..];
        } else {
            let Some(end) = rest.find('<') else {
                assert!(
                    stack.is_empty() && rest.trim().is_empty(),
                    "text outside root"
                );
                break;
            };
            let t = &rest[..end];
            assert!(!t.contains('>'), "raw > in text");
            match stack.last_mut() {
                Some(top) => top.text.push_str(&unescape(t)),
                None => assert!(t.trim().is_empty(), "text outside root"),
            }
            rest = &rest[end..];
        }
    }
    assert!(stack.is_empty(), "unclosed element");
    root.expect("no root")
}

/// Child order of the XSD `component` sequence, restricted to what we write.
const COMPONENT_ORDER: &[&str] = &["name", "version", "licenses", "cpe", "purl", "properties"];

fn assert_in_order(el: &El, order: &[&str]) {
    let idx: Vec<usize> = el
        .names()
        .iter()
        .map(|n| {
            order
                .iter()
                .position(|o| o == n)
                .unwrap_or_else(|| panic!("unexpected <{n}>"))
        })
        .collect();
    assert!(
        idx.windows(2).all(|w| w[0] < w[1]),
        "{:?} out of XSD order",
        el.names()
    );
}

fn check_component(c: &El, j: &Value) {
    assert_in_order(c, COMPONENT_ORDER);
    assert_eq!(c.attr("bom-ref"), j["bom-ref"].as_str());
    assert_eq!(c.attr("type"), j["type"].as_str());
    assert_eq!(c.child("name").unwrap().text, j["name"].as_str().unwrap());
    assert_eq!(c.child("purl").map(|e| e.text.as_str()), j["purl"].as_str());
    assert_eq!(
        c.child("version").map(|e| e.text.as_str()),
        j["version"].as_str()
    );
    assert_eq!(c.child("cpe").map(|e| e.text.as_str()), j["cpe"].as_str());
    let want = j["licenses"].as_array().cloned().unwrap_or_default();
    let got: Vec<&El> = c
        .child("licenses")
        .map(|l| l.kids.iter().collect())
        .unwrap_or_default();
    assert_eq!(want.len(), got.len());
    for (w, g) in want.iter().zip(got) {
        if let Some(e) = w["expression"].as_str() {
            assert_eq!((g.name.as_str(), g.text.as_str()), ("expression", e));
        } else {
            let (k, v) = w["license"].as_object().unwrap().iter().next().unwrap();
            assert_eq!(g.name, "license");
            assert_eq!(g.kids[0].name, *k);
            assert_eq!(g.kids[0].text, v.as_str().unwrap());
        }
    }
    if let Some(props) = j["properties"].as_array() {
        let got = &c.child("properties").unwrap().kids;
        assert_eq!(props.len(), got.len());
        for (w, g) in props.iter().zip(got) {
            assert_eq!(g.attr("name"), w["name"].as_str());
            assert_eq!(g.text, w["value"].as_str().unwrap());
        }
    }
}

#[test]
fn cyclonedx_xml_is_well_formed_and_matches_the_json_document() {
    let r = report();
    let json = cyclonedx::document(&r);
    let root = parse_xml(&plain(Format::CyclonedxXml, &r));
    assert_eq!(root.name, "bom");
    assert_eq!(root.attr("xmlns"), Some(cyclonedx_xml::NAMESPACE));
    assert_eq!(root.attr("version"), Some("1"));
    assert_eq!(root.attr("serialNumber"), json["serialNumber"].as_str());
    assert_eq!(root.names(), ["metadata", "components", "dependencies"]);
    let meta = root.child("metadata").unwrap();
    assert_eq!(meta.names(), ["tools", "component"]);
    check_component(
        meta.child("component").unwrap(),
        &json["metadata"]["component"],
    );
    let comps = &root.child("components").unwrap().kids;
    let jc = json["components"].as_array().unwrap();
    assert_eq!(comps.len(), jc.len());
    for (c, j) in comps.iter().zip(jc) {
        check_component(c, j);
    }
    let deps = &root.child("dependencies").unwrap().kids;
    let jd = json["dependencies"].as_array().unwrap();
    assert_eq!(deps.len(), jd.len());
    for (d, j) in deps.iter().zip(jd) {
        assert_eq!(d.attr("ref"), j["ref"].as_str());
        let to: Vec<&str> = d.kids.iter().map(|k| k.attr("ref").unwrap()).collect();
        let want: Vec<&str> = j["dependsOn"]
            .as_array()
            .unwrap()
            .iter()
            .map(|v| v.as_str().unwrap())
            .collect();
        assert_eq!(to, want);
    }
}

#[test]
fn cyclonedx_xml_escapes_and_handles_empty_report() {
    let text = plain(Format::CyclonedxXml, &report());
    assert!(text.contains("my &lt;app&gt; &amp; &quot;co&quot;"));
    let empty = Report::new(Tool::new("0.1.0", "2025.1.0"), ".");
    let root = parse_xml(&plain(Format::CyclonedxXml, &empty));
    assert!(root.child("components").unwrap().kids.is_empty());
    assert_eq!(root.child("dependencies").unwrap().kids.len(), 1);
}

#[test]
fn spdx_json_validates_against_2_3_schema() {
    let validator = jsonschema::validator_for(&schema("spdx-2.3.schema.json")).unwrap();
    for r in [report(), Report::new(Tool::new("0.1.0", "2025.1.0"), ".")] {
        let doc: Value = serde_json::from_str(&plain(Format::SpdxJson, &r)).unwrap();
        let errs: Vec<String> = validator
            .iter_errors(&doc)
            .map(|e| format!("{e} at {}", e.instance_path))
            .collect();
        assert!(errs.is_empty(), "{errs:#?}\n{doc:#}");
    }
}

#[test]
fn spdx_json_content() {
    let doc = spdx::document(&report());
    assert_eq!(doc["spdxVersion"], "SPDX-2.3");
    assert_eq!(doc["creationInfo"]["created"], "1970-01-01T00:00:00Z");
    let pk = doc["packages"].as_array().unwrap();
    assert_eq!(pk.len(), 5);
    let by_name = |n: &str| pk.iter().find(|p| p["name"] == n).unwrap();
    assert_eq!(by_name("a")["licenseDeclared"], "MIT");
    assert_eq!(by_name("b")["licenseDeclared"], "Apache-2.0 OR MIT");
    assert_eq!(by_name("d")["licenseDeclared"], "NOASSERTION");
    for p in pk {
        assert_eq!(p["licenseConcluded"], "NOASSERTION");
        assert_eq!(p["downloadLocation"], "NOASSERTION");
        assert_eq!(p["copyrightText"], "NOASSERTION");
    }
    let custom = by_name("c")["licenseDeclared"].as_str().unwrap();
    assert!(custom.starts_with("LicenseRef-"));
    assert_eq!(doc["hasExtractedLicensingInfos"][0]["licenseId"], custom);
    assert_eq!(by_name("a")["externalRefs"].as_array().unwrap().len(), 2);
    // root -> direct packages (a, d); a -> b; b -> c; the edge to an unknown purl is dropped
    let rel: Vec<(String, String)> = doc["relationships"]
        .as_array()
        .unwrap()
        .iter()
        .filter(|r| r["relationshipType"] == "DEPENDS_ON")
        .map(|r| {
            (
                r["spdxElementId"].as_str().unwrap().into(),
                r["relatedSpdxElement"].as_str().unwrap().into(),
            )
        })
        .collect();
    assert_eq!(rel.len(), 4);
    let id = |n: &str| by_name(n)["SPDXID"].as_str().unwrap().to_owned();
    assert!(rel.contains(&("SPDXRef-Package-root".into(), id("a"))));
    assert!(rel.contains(&(id("a"), id("b"))));
    assert!(rel.contains(&(id("b"), id("c"))));
}

#[test]
fn spdx_tag_value_content() {
    let text = plain(Format::SpdxTv, &report());
    let lines: Vec<&str> = text.lines().collect();
    assert_eq!(lines[0], "SPDXVersion: SPDX-2.3");
    for l in lines
        .iter()
        .filter(|l| !l.is_empty() && !l.starts_with('#'))
    {
        assert!(l.split_once(": ").is_some(), "bad line {l}");
    }
    let count = |p: &str| lines.iter().filter(|l| l.starts_with(p)).count();
    assert_eq!(count("PackageName: "), 5);
    assert_eq!(count("PackageLicenseDeclared: NOASSERTION"), 2);
    assert_eq!(count("Relationship: "), 5);
    assert_eq!(count("LicenseID: LicenseRef-"), 1);
    assert!(text.contains("DocumentName: my <app> & \"co\"\n"));
    assert!(text.contains("ExternalRef: PACKAGE-MANAGER purl pkg:npm/a@1.0.0\n"));
}

#[test]
fn tag_value_is_a_projection_of_the_json_document() {
    let r = report();
    let doc = spdx::document(&r);
    let text = plain(Format::SpdxTv, &r);
    for p in doc["packages"].as_array().unwrap() {
        let id = p["SPDXID"].as_str().unwrap();
        let lic = p["licenseDeclared"].as_str().unwrap();
        assert!(text.contains(&format!("SPDXID: {id}\n")));
        assert!(text.contains(&format!("PackageLicenseDeclared: {lic}\n")));
    }
    let ns = doc["documentNamespace"].as_str().unwrap();
    assert!(text.contains(&format!("DocumentNamespace: {ns}\n")));
}

#[test]
fn new_formats_are_byte_stable_and_order_independent() {
    let r = report();
    let mut r2 = r.clone();
    r2.packages.reverse();
    r2.dependencies.reverse();
    for f in [Format::CyclonedxXml, Format::SpdxJson, Format::SpdxTv] {
        assert_eq!(plain(f, &r), plain(f, &r.clone()), "{f}");
        assert_eq!(plain(f, &r), plain(f, &r2), "{f}");
    }
}

#[test]
fn new_format_names_parse() {
    for n in ["cyclonedx-xml", "spdx-json", "spdx-tv"] {
        assert_eq!(n.parse::<Format>().unwrap().as_str(), n);
    }
}
