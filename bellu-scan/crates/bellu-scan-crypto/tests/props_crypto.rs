//! Property tests of the Crypto_Engine certificate and key checks (Property 60).
//! Certificates and keys are built from dummy bytes (Req 43.14), so no real key
//! is stored. The DER builder is independent of the parser under test.
use bellu_scan_config::Settings;
use bellu_scan_core::{ArtifactStore, BufferSink, Engine, Interest, NetPolicy, ScanContext};
use bellu_scan_crypto::{
    CURVES, CryptoEngine, MIN_CURVE_FIELD_BITS, RULE_EXPIRED, RULE_SMALL_KEY, RULE_WEAK_CURVE,
    RULE_WEAK_SIGNATURE,
};
use bellu_scan_finding::{RelPath, Severity};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_walker::FileMeta;
use proptest::prelude::*;
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, OnceLock};

fn temp_dir() -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-crypto-props-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}

fn pack() -> Arc<RulePack> {
    static PACK: OnceLock<Arc<RulePack>> = OnceLock::new();
    PACK.get_or_init(|| {
        let pack = RulePack::load(&LoadOptions {
            skip_builtin: true,
            user_dir: Some(PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../rules/crypto")),
            ..LoadOptions::default()
        })
        .unwrap_or_else(|e| panic!("{e}"));
        Arc::new(pack)
    })
    .clone()
}

fn context(root: PathBuf) -> ScanContext {
    let pack = pack();
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(Settings::defaults(None)),
        rules: pack,
        selected_rules: Arc::new(selected),
        cache: None,
        artifacts: Arc::new(ArtifactStore::default()),
        net: NetPolicy {
            offline: true,
            proxy_unix: None,
        },
        target_root: root,
    }
}

// ---- DER builder ----

fn der(tag: u8, content: &[u8]) -> Vec<u8> {
    let mut out = vec![tag];
    if content.len() < 128 {
        out.push(content.len() as u8);
    } else {
        assert!(content.len() < 65536);
        out.extend([0x82, (content.len() >> 8) as u8, content.len() as u8]);
    }
    out.extend(content);
    out
}

fn oid(dotted: &str) -> Vec<u8> {
    let n: Vec<u64> = dotted.split('.').map(|p| p.parse().unwrap()).collect();
    let mut body = vec![(n[0] * 40 + n[1]) as u8];
    for &a in &n[2..] {
        let mut chunk = vec![(a & 0x7f) as u8];
        let mut v = a >> 7;
        while v > 0 {
            chunk.push(((v & 0x7f) as u8) | 0x80);
            v >>= 7;
        }
        chunk.reverse();
        body.extend(chunk);
    }
    der(0x06, &body)
}

/// A dummy positive INTEGER of exactly `bits` bits, filled with 0xa5 bytes.
fn int_bits(bits: u32) -> Vec<u8> {
    let bytes = bits.div_ceil(8) as usize;
    let mut v = vec![0xa5u8; bytes];
    let top = bits as usize - (bytes - 1) * 8;
    v[0] = ((1u16 << top) - 1) as u8;
    if v[0] & 0x80 != 0 {
        v.insert(0, 0);
    }
    der(0x02, &v)
}

fn alg(o: &str) -> Vec<u8> {
    der(0x30, &[oid(o), der(0x05, &[])].concat())
}

const RSA_OID: &str = "1.2.840.113549.1.1.1";
const EC_OID: &str = "1.2.840.10045.2.1";
const ED_OID: &str = "1.3.101.112";
const UNKNOWN_OID: &str = "1.2.3.4.5";

#[derive(Debug, Clone)]
enum Key {
    Rsa(u32),
    RsaUnknownSize,
    Ec(usize),
    EcUnknownCurve,
    Ed25519,
}

#[derive(Debug, Clone, Copy)]
enum Shape {
    CertDer,
    CertPem,
    PublicPem,
    PrivatePem,
}

impl Shape {
    fn is_cert(self) -> bool {
        matches!(self, Shape::CertDer | Shape::CertPem)
    }
}

fn rsa_body(modulus: Vec<u8>) -> Vec<u8> {
    der(0x30, &[modulus, der(0x02, &[1, 0, 1])].concat())
}

fn spki(key: &Key) -> Vec<u8> {
    match key {
        Key::Rsa(_) | Key::RsaUnknownSize => {
            let modulus = match key {
                Key::Rsa(b) => int_bits(*b),
                _ => der(0x02, &[0, 0]),
            };
            let bits = [vec![0u8], rsa_body(modulus)].concat();
            der(0x30, &[alg(RSA_OID), der(0x03, &bits)].concat())
        }
        Key::Ec(_) | Key::EcUnknownCurve => der(
            0x30,
            &[
                der(0x30, &[oid(EC_OID), oid(&curve_oid(key))].concat()),
                der(0x03, &[0, 4, 1, 2, 3]),
            ]
            .concat(),
        ),
        Key::Ed25519 => der(
            0x30,
            &[der(0x30, &oid(ED_OID)), der(0x03, &[0, 9, 9, 9])].concat(),
        ),
    }
}

fn curve_oid(key: &Key) -> String {
    match key {
        Key::Ec(i) => CURVES[*i].oid.to_owned(),
        _ => UNKNOWN_OID.to_owned(),
    }
}

fn private_pem(key: &Key) -> String {
    match key {
        Key::Rsa(_) | Key::RsaUnknownSize => {
            let modulus = match key {
                Key::Rsa(b) => int_bits(*b),
                _ => der(0x02, &[0, 0]),
            };
            let body = der(
                0x30,
                &[der(0x02, &[0]), modulus, der(0x02, &[1, 0, 1])].concat(),
            );
            pem(
                "PRIVATE KEY",
                &der(
                    0x30,
                    &[der(0x02, &[0]), alg(RSA_OID), der(0x04, &body)].concat(),
                ),
            )
        }
        Key::Ec(_) | Key::EcUnknownCurve => pem(
            "EC PRIVATE KEY",
            &der(
                0x30,
                &[
                    der(0x02, &[1]),
                    der(0x04, &[0xa5; 8]),
                    der(0xa0, &oid(&curve_oid(key))),
                ]
                .concat(),
            ),
        ),
        Key::Ed25519 => pem(
            "PRIVATE KEY",
            &der(
                0x30,
                &[
                    der(0x02, &[0]),
                    der(0x30, &oid(ED_OID)),
                    der(0x04, &[0xa5; 8]),
                ]
                .concat(),
            ),
        ),
    }
}

fn cert(sig_oid: &str, not_after: &[u8], spki: &[u8]) -> Vec<u8> {
    let name = der(0x30, &[]);
    let validity = der(
        0x30,
        &[der(0x17, b"200101000000Z"), der(0x17, not_after)].concat(),
    );
    let tbs = der(
        0x30,
        &[
            der(0xa0, &der(0x02, &[2])),
            der(0x02, &[1]),
            alg(sig_oid),
            name.clone(),
            validity,
            name,
            spki.to_vec(),
        ]
        .concat(),
    );
    der(
        0x30,
        &[tbs, alg(sig_oid), der(0x03, &[0, 1, 2, 3])].concat(),
    )
}

fn pem(tag: &str, data: &[u8]) -> String {
    const T: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut b = String::new();
    for c in data.chunks(3) {
        let n = (u32::from(c[0]) << 16)
            | (u32::from(*c.get(1).unwrap_or(&0)) << 8)
            | u32::from(*c.get(2).unwrap_or(&0));
        for i in 0..4 {
            if i <= c.len() {
                b.push(T[((n >> (18 - 6 * i)) & 63) as usize] as char);
            } else {
                b.push('=');
            }
        }
    }
    let body: Vec<&str> = b
        .as_bytes()
        .chunks(64)
        .map(|c| std::str::from_utf8(c).unwrap())
        .collect();
    format!(
        "-----BEGIN {tag}-----\n{}\n-----END {tag}-----\n",
        body.join("\n")
    )
}

/// Days since 1970-01-01, computed here so the test does not reuse the code under test.
fn days(y: i64, m: i64, d: i64) -> i64 {
    let (y, m) = if m <= 2 { (y - 1, m + 12) } else { (y, m) };
    365 * y + y / 4 - y / 100 + y / 400 + (153 * (m - 3) + 2) / 5 + d - 719_469
}

/// `(unix seconds, UTCTime text)` of a calendar time in 1990..2049.
fn not_after(y: i64, mo: i64, d: i64, h: i64, mi: i64, s: i64) -> (i64, String) {
    let secs = days(y, mo, d) * 86_400 + h * 3600 + mi * 60 + s;
    (
        secs,
        format!("{:02}{mo:02}{d:02}{h:02}{mi:02}{s:02}Z", y % 100),
    )
}

// ---- strategies ----

fn key_strategy() -> impl Strategy<Value = Key> {
    prop_oneof![
        prop_oneof![
            Just(2047u32),
            Just(2048),
            Just(2049),
            Just(1024),
            Just(512),
            Just(4096)
        ]
        .prop_map(Key::Rsa),
        (8u32..4200).prop_map(Key::Rsa),
        Just(Key::RsaUnknownSize),
        (0..CURVES.len()).prop_map(Key::Ec),
        Just(Key::EcUnknownCurve),
        Just(Key::Ed25519),
    ]
}

/// Weak (MD5, SHA-1), strong and unknown signature OIDs.
const SIG_OIDS: &[(&str, bool)] = &[
    ("1.2.840.113549.1.1.4", true),
    ("1.3.14.3.2.3", true),
    ("1.2.840.113549.1.1.5", true),
    ("1.3.14.3.2.29", true),
    ("1.2.840.10040.4.3", true),
    ("1.2.840.10045.4.1", true),
    ("1.2.840.113549.1.1.11", false),
    ("1.2.840.113549.1.1.12", false),
    ("1.2.840.10045.4.3.2", false),
    ("1.3.101.112", false),
    (UNKNOWN_OID, false),
];

#[derive(Debug, Clone)]
struct Case {
    key: Key,
    shape: Shape,
    sig: usize,
    /// `None`: the notAfter element is not a time.
    not_after: Option<(i64, String)>,
    now: i64,
}

fn case_strategy() -> impl Strategy<Value = Case> {
    let shape = prop_oneof![
        Just(Shape::CertDer),
        Just(Shape::CertPem),
        Just(Shape::PublicPem),
        Just(Shape::PrivatePem),
    ];
    let time = (
        1990i64..2050,
        1i64..=12,
        1i64..=28,
        0i64..24,
        0i64..60,
        0i64..60,
    )
        .prop_map(|(y, mo, d, h, mi, s)| not_after(y, mo, d, h, mi, s));
    let delta = prop_oneof![Just(-1i64), Just(0), Just(1), -100_000_000i64..100_000_000];
    (
        key_strategy(),
        shape,
        0..SIG_OIDS.len(),
        prop::option::weighted(0.85, time),
        delta,
        0i64..3_000_000_000,
    )
        .prop_map(|(key, shape, sig, na, delta, any_now)| {
            let now = na.as_ref().map_or(any_now, |(s, _)| s + delta);
            Case {
                key,
                shape,
                sig,
                not_after: na,
                now,
            }
        })
}

fn file_for(case: &Case) -> (&'static str, Vec<u8>) {
    match case.shape {
        Shape::CertDer | Shape::CertPem => {
            let na = case
                .not_after
                .as_ref()
                .map_or_else(|| b"not a time".to_vec(), |(_, t)| t.clone().into_bytes());
            let c = cert(SIG_OIDS[case.sig].0, &na, &spki(&case.key));
            match case.shape {
                Shape::CertDer => ("c.der", c),
                _ => ("c.pem", pem("CERTIFICATE", &c).into_bytes()),
            }
        }
        Shape::PublicPem => ("k.pem", pem("PUBLIC KEY", &spki(&case.key)).into_bytes()),
        Shape::PrivatePem => ("k.key", private_pem(&case.key).into_bytes()),
    }
}

/// Rule ids and severities of the four checks, plus all text a Finding or
/// artifact holds, from one fresh Engine run over one file.
fn run(name: &str, bytes: &[u8], now: i64) -> (Vec<(String, Severity)>, String) {
    let dir = temp_dir();
    fs::write(dir.join(name), bytes).unwrap();
    let ctx = context(dir.clone());
    let e = CryptoEngine::with_now(now);
    e.prepare(&ctx).unwrap();
    let meta = FileMeta {
        path: RelPath::parse(name).unwrap(),
        size: bytes.len() as u64,
        binary: false,
        minified: false,
        vendored: false,
        generated: false,
    };
    assert_eq!(e.wants(&meta), Interest::Skip);
    let mut sink = BufferSink::default();
    e.finish(&ctx, &mut sink).unwrap();
    let mut found = Vec::new();
    let mut text = format!("{:?}", sink.artifacts);
    for r in &sink.findings {
        let f = &r.finding;
        text.push_str(&format!(
            "{}\n{}\n{}\n",
            f.title(),
            f.description(),
            f.evidence()
        ));
        let id = f.rule_id().to_owned();
        if [
            RULE_EXPIRED,
            RULE_SMALL_KEY,
            RULE_WEAK_CURVE,
            RULE_WEAK_SIGNATURE,
        ]
        .contains(&id.as_str())
        {
            found.push((id, f.severity()));
        }
    }
    found.sort();
    let _ = fs::remove_dir_all(dir);
    (found, text)
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(128))]

    // Feature: bellu-scan, Property 60: Certificate expiry and key-strength checks
    /// **Validates: Requirements 29.7, 29.8, 29.9, 29.10, 7.16**
    #[test]
    fn prop60_certificate_expiry_and_key_strength_checks(case in case_strategy()) {
        let (name, bytes) = file_for(&case);
        let (found, text) = run(name, &bytes, case.now);

        let mut want: Vec<(String, Severity)> = Vec::new();
        if case.shape.is_cert()
            && case.not_after.as_ref().is_some_and(|(s, _)| *s < case.now)
        {
            want.push((RULE_EXPIRED.to_owned(), Severity::Medium));
        }
        if matches!(case.key, Key::Rsa(b) if b < 2048) {
            want.push((RULE_SMALL_KEY.to_owned(), Severity::High));
        }
        if matches!(case.key, Key::Ec(i) if CURVES[i].field_bits < MIN_CURVE_FIELD_BITS) {
            want.push((RULE_WEAK_CURVE.to_owned(), Severity::High));
        }
        if case.shape.is_cert() && SIG_OIDS[case.sig].1 {
            want.push((RULE_WEAK_SIGNATURE.to_owned(), Severity::Medium));
        }
        want.sort();
        prop_assert_eq!(&found, &want, "case {:?}", case);

        // The result depends only on the bytes and `now`: a second cold run
        // in another directory agrees.
        let (again, text2) = run(name, &bytes, case.now);
        prop_assert_eq!(found, again);
        prop_assert_eq!(&text, &text2);

        // No private-key field beyond algorithm and size: the dummy key bytes
        // (0xa5 filler, base64 `paWl`) appear in no Finding or artifact.
        if matches!(case.shape, Shape::PrivatePem) {
            prop_assert!(!text.contains("paWl") && !text.contains("a5a5a5"), "{}", text);
        }
    }
}

proptest! {
    #![proptest_config(ProptestConfig::with_cases(128))]

    // Feature: bellu-scan, Property 60: Certificate expiry and key-strength checks
    /// **Validates: Requirements 29.7**
    #[test]
    fn prop60_expiry_boundary_is_strict(
        t in (1990i64..2050, 1i64..=12, 1i64..=28, 0i64..24, 0i64..60, 0i64..60),
    ) {
        let (secs, text) = not_after(t.0, t.1, t.2, t.3, t.4, t.5);
        let c = cert("1.2.840.113549.1.1.11", text.as_bytes(), &spki(&Key::Rsa(2048)));
        let expired = |now: i64| {
            run("c.der", &c, now).0.iter().any(|(id, _)| id == RULE_EXPIRED)
        };
        prop_assert!(!expired(secs - 1));
        prop_assert!(!expired(secs));
        prop_assert!(expired(secs + 1));
    }
}
