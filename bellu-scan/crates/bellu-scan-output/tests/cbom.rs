//! `--format cbom` (Requirements 4.14, 29.12): CycloneDX 1.6 validity, byte
//! stability and content. Property 61 (CBOM validity and stability) is the proptest here.
use std::path::PathBuf;
use std::sync::OnceLock;

use bellu_scan_finding::{
    CodeDetails, CryptoAsset, CryptoAssetKind, CryptoFormat, CryptoOccurrence, Details, Engine,
    Finding, FingerprintSource, LineRange, NewFinding, RelPath, Report, Severity, Tool,
};
use bellu_scan_output::{Format, RenderOptions, cbom, render};
use proptest::prelude::*;
use serde_json::Value;

fn load(name: &str) -> Value {
    let path = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
        .join("../../testdata/schemas")
        .join(name);
    serde_json::from_str(&std::fs::read_to_string(&path).unwrap()).unwrap()
}

fn validator() -> &'static jsonschema::Validator {
    static V: OnceLock<jsonschema::Validator> = OnceLock::new();
    V.get_or_init(|| {
        let base = "http://cyclonedx.org/schema/";
        let mut opts = jsonschema::options();
        for name in ["spdx.schema.json", "jsf-0.82.schema.json"] {
            opts = opts.with_resource(
                format!("{base}{name}"),
                jsonschema::Resource::from_contents(load(name)).unwrap(),
            );
        }
        opts.build(&load("bom-1.6.schema.json")).unwrap()
    })
}

fn errors(doc: &Value) -> Vec<String> {
    validator()
        .iter_errors(doc)
        .map(|e| format!("{} at {}", e, e.instance_path))
        .collect()
}

fn asset(
    kind: CryptoAssetKind,
    alg: &str,
    bits: Option<u32>,
    file: &str,
    line: u32,
) -> CryptoAsset {
    let cert = kind == CryptoAssetKind::Certificate;
    CryptoAsset {
        kind,
        format: CryptoFormat::Pem,
        algorithm: alg.to_owned(),
        oid: Some("1.2.840.113549.1.1.1".to_owned()),
        key_bits: bits,
        curve: None,
        parameter_set: None,
        signature_algorithm: cert.then(|| "sha256WithRSAEncryption".to_owned()),
        signature_oid: cert.then(|| "1.2.840.113549.1.1.11".to_owned()),
        not_after: cert.then(|| "2030-01-01T00:00:00Z".to_owned()),
        key_digest: (kind != CryptoAssetKind::PrivateKey)
            .then(|| format!("{alg}{}", bits.unwrap_or(0))),
        quantum_vulnerable: true,
        occurrences: vec![CryptoOccurrence {
            file: RelPath::parse(file).unwrap(),
            line,
        }],
    }
}

fn inventory_finding(alg: &str, bits: Option<u32>, file: &str, line: u32) -> Finding {
    let mut tags = vec![
        "crypto".to_owned(),
        "pqc-inventory".to_owned(),
        format!("algorithm:{alg}"),
    ];
    tags.extend(bits.map(|b| format!("key-bits:{b}")));
    Finding::new(NewFinding {
        rule_id: "crypto.python.inventory".into(),
        title: "Quantum-vulnerable public-key algorithm in use".into(),
        description: "RSA is used here.".into(),
        severity: Severity::Info,
        file: RelPath::parse(file).unwrap(),
        lines: LineRange::new(line, line).unwrap(),
        evidence: "RSA".into(),
        fingerprint: FingerprintSource::Snippet("x"),
        tags,
        engines: vec![Engine::Crypto],
        resolution: None,
        details: Details::Code(CodeDetails {
            language: "python".into(),
            cwe: "CWE-327".into(),
            trace: vec![],
            context: None,
            fix: None,
        }),
    })
    .unwrap()
}

fn report(assets: Vec<CryptoAsset>, findings: Vec<Finding>) -> Report {
    let mut r = Report::new(Tool::new("0.1.0", "2025.1.0"), "target");
    r.crypto_assets = assets;
    r.findings = findings;
    r
}

fn text(r: &Report) -> String {
    render(Format::Cbom, r, &RenderOptions::default()).unwrap()
}

fn sample() -> Report {
    let mut cert = asset(
        CryptoAssetKind::Certificate,
        "RSA",
        Some(2048),
        "certs/a.crt",
        1,
    );
    cert.occurrences.push(CryptoOccurrence {
        file: RelPath::parse("certs/b.pem").unwrap(),
        line: 7,
    });
    let key = asset(
        CryptoAssetKind::PublicKey,
        "RSA",
        Some(2048),
        "keys/a.pub",
        1,
    );
    let private = asset(
        CryptoAssetKind::PrivateKey,
        "RSA",
        Some(2048),
        "keys/a.key",
        1,
    );
    let mut ec = asset(CryptoAssetKind::PublicKey, "EC", None, "keys/ec.pem", 1);
    ec.curve = Some("P-256".into());
    ec.oid = Some("1.2.840.10045.2.1".into());
    report(
        vec![cert, key, private, ec],
        vec![
            inventory_finding("RSA", Some(3072), "src/a.py", 4),
            inventory_finding("ECDH", None, "src/b.py", 9),
        ],
    )
}

#[test]
fn empty_report_is_a_valid_cbom_with_no_components() {
    let r = report(vec![], vec![]);
    let doc: Value = serde_json::from_str(&text(&r)).unwrap();
    assert_eq!(errors(&doc), Vec::<String>::new());
    assert_eq!(doc["specVersion"], "1.6");
    assert_eq!(doc["components"].as_array().unwrap().len(), 0);
    assert!(doc["metadata"].get("timestamp").is_none());
}

#[test]
fn cbom_validates_and_lists_algorithms_certificates_and_keys() {
    let r = sample();
    let doc: Value = serde_json::from_str(&text(&r)).unwrap();
    assert_eq!(errors(&doc), Vec::<String>::new());
    let comps = doc["components"].as_array().unwrap();
    assert!(comps.iter().all(|c| c["type"] == "cryptographic-asset"));
    let of = |t: &str| {
        comps
            .iter()
            .filter(|c| c["cryptoProperties"]["assetType"] == t)
            .count()
    };
    // RSA-2048, RSA-3072 (source), sha256WithRSAEncryption, EC-P-256, ECDH.
    assert_eq!(of("algorithm"), 5, "{doc:#}");
    assert_eq!(of("certificate"), 1);
    // The certificate key and the PUBLIC KEY block are one key; plus the
    // private key and the EC key.
    assert_eq!(of("related-crypto-material"), 3);
    let cert = comps
        .iter()
        .find(|c| c["cryptoProperties"]["assetType"] == "certificate")
        .unwrap();
    let props = &cert["cryptoProperties"]["certificateProperties"];
    assert_eq!(props["notValidAfter"], "2030-01-01T00:00:00Z");
    assert_eq!(cert["evidence"]["occurrences"].as_array().unwrap().len(), 2);
    // References resolve to components of the document.
    let refs: Vec<&str> = comps.iter().filter_map(|c| c["bom-ref"].as_str()).collect();
    for k in ["signatureAlgorithmRef", "subjectPublicKeyRef"] {
        assert!(refs.contains(&props[k].as_str().unwrap()), "{k}");
    }
    // Quantum-vulnerable algorithms carry NIST quantum security level 0.
    let rsa = comps.iter().find(|c| c["name"] == "RSA-3072").unwrap();
    assert_eq!(
        rsa["cryptoProperties"]["algorithmProperties"]["nistQuantumSecurityLevel"],
        0
    );
    assert_eq!(rsa["cryptoProperties"]["oid"], "1.2.840.113549.1.1.1");
    // No subject, issuer or serial number is written.
    let s = text(&r);
    assert!(!s.contains("subjectName") && !s.contains("issuerName") && !s.contains("serial\":"));
}

#[test]
fn timestamp_only_when_given() {
    let r = sample();
    let with = cbom::render_at(&r, Some(1_700_000_000)).unwrap();
    let doc: Value = serde_json::from_str(&with).unwrap();
    assert_eq!(doc["metadata"]["timestamp"], "2023-11-14T22:13:20Z");
    assert_eq!(errors(&doc), Vec::<String>::new());
    let without = cbom::render_at(&r, None).unwrap();
    assert_ne!(with, without);
    assert!(!without.contains("timestamp"));
}

fn arb_asset() -> impl Strategy<Value = CryptoAsset> {
    (
        prop::sample::select(vec![
            CryptoAssetKind::Certificate,
            CryptoAssetKind::PublicKey,
            CryptoAssetKind::PrivateKey,
        ]),
        prop::sample::select(vec![
            ("RSA", Some(1024u32)),
            ("RSA", Some(2048)),
            ("RSA", None),
            ("DSA", Some(2048)),
        ]),
        prop::sample::select(vec!["a.pem", "b.crt", "d/c.key", "d/e.der"]),
        1u32..30,
    )
        .prop_map(|(kind, (alg, bits), file, line)| asset(kind, alg, bits, file, line))
}

proptest! {
    /// Property 61: for any crypto assets and inventory Findings, the CBOM is
    /// valid CycloneDX 1.6, is identical for any order of the inputs and for
    /// repeated runs, and has unique `bom-ref`s.
    /// **Validates: Requirements 4.14, 29.12**
    #[test]
    fn cbom_is_valid_and_byte_stable(
        assets in prop::collection::vec(arb_asset(), 0..8),
        seed in any::<u64>(),
    ) {
        let findings = vec![
            inventory_finding("RSA", Some(2048), "src/a.py", 3),
            inventory_finding("DH", None, "src/b.py", 5),
        ];
        let a = report(assets.clone(), findings.clone());
        let mut shuffled = assets;
        // A deterministic permutation from the seed.
        let n = shuffled.len();
        if n > 1 {
            for i in (1..n).rev() {
                let j = usize::try_from(seed.wrapping_mul(0x9E37_79B9_7F4A_7C15).rotate_left(u32::try_from(i).unwrap()) % (i as u64 + 1)).unwrap();
                shuffled.swap(i, j);
            }
        }
        let mut f2 = findings;
        f2.reverse();
        let b = report(shuffled, f2);
        let (ta, tb) = (text(&a), text(&b));
        prop_assert_eq!(&ta, &tb);
        prop_assert_eq!(&ta, &text(&a));
        let doc: Value = serde_json::from_str(&ta).unwrap();
        prop_assert_eq!(errors(&doc), Vec::<String>::new());
        let mut refs: Vec<String> = doc["components"].as_array().unwrap().iter()
            .map(|c| c["bom-ref"].as_str().unwrap().to_owned()).collect();
        let before = refs.len();
        refs.sort();
        refs.dedup();
        prop_assert_eq!(before, refs.len());
    }
}
#[test]
fn post_quantum_and_cnsa_status_are_written_and_validate() {
    let mut kem = asset(
        CryptoAssetKind::PublicKey,
        "ML-KEM",
        None,
        "keys/kem.pub",
        1,
    );
    kem.oid = Some("2.16.840.1.101.3.4.4.3".into());
    kem.parameter_set = Some("1024".into());
    kem.quantum_vulnerable = false;
    let mut dsa = asset(
        CryptoAssetKind::PublicKey,
        "ML-DSA",
        None,
        "keys/dsa.pub",
        1,
    );
    dsa.oid = Some("2.16.840.1.101.3.4.3.18".into());
    dsa.parameter_set = Some("65".into());
    dsa.quantum_vulnerable = false;
    let rsa = asset(
        CryptoAssetKind::PublicKey,
        "RSA",
        Some(2048),
        "keys/r.pub",
        1,
    );
    let r = report(vec![kem, dsa, rsa], vec![]);
    let doc: Value = serde_json::from_str(&text(&r)).unwrap();
    assert_eq!(errors(&doc), Vec::<String>::new());
    let comps = doc["components"].as_array().unwrap();
    let find = |n: &str| comps.iter().find(|c| c["name"] == n).unwrap();
    let prop = |c: &Value, k: &str| {
        c["properties"]
            .as_array()
            .and_then(|p| p.iter().find(|x| x["name"] == k))
            .map(|x| x["value"].clone())
    };
    let kem = find("ML-KEM-1024");
    assert_eq!(
        kem["cryptoProperties"]["algorithmProperties"]["nistQuantumSecurityLevel"],
        5
    );
    assert_eq!(prop(kem, "bellu-scan:cnsa-2.0"), Some("approved".into()));
    assert_eq!(prop(kem, "bellu-scan:post-quantum"), Some("true".into()));
    assert_eq!(prop(kem, "bellu-scan:quantum-vulnerable"), None);
    assert_eq!(
        prop(find("ML-DSA-65"), "bellu-scan:cnsa-2.0"),
        Some("not-approved".into())
    );
    assert_eq!(
        prop(find("RSA-2048"), "bellu-scan:cnsa-2.0"),
        Some("replace".into())
    );
    let summary = doc["metadata"]["properties"].as_array().unwrap();
    let get = |k: &str| {
        summary
            .iter()
            .find(|p| p["name"] == format!("bellu-scan:cbom:{k}"))
            .map(|p| p["value"].clone())
    };
    assert_eq!(get("algorithms"), Some("3".into()));
    assert_eq!(get("quantum-vulnerable-algorithms"), Some("1".into()));
    assert_eq!(get("post-quantum-algorithms"), Some("2".into()));
    assert_eq!(get("cnsa-2.0-approved-algorithms"), Some("1".into()));
}
