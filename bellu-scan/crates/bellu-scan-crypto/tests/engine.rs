//! Crypto_Engine: source rules, certificate and key files (task 14.2).
//! Fixtures are written by the Bellu Code team (Req 43.14); certificates and
//! keys are built from dummy bytes in this file, so no real key is stored.
use bellu_scan_config::Settings;
use bellu_scan_core::{
    ArtifactStore, Budget, BufferSink, Engine, Interest, NetPolicy, ScanContext,
};
use bellu_scan_crypto::CryptoEngine;
use bellu_scan_finding::{Details, Engine as EngineName, Kind, RelPath, Severity};
use bellu_scan_rules::{LoadOptions, RulePack};
use bellu_scan_walker::{FileInput, FileMeta};
use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;
fn temp_dir() -> PathBuf {
    static N: AtomicUsize = AtomicUsize::new(0);
    let dir = std::env::temp_dir().join(format!(
        "bellu-scan-crypto-test-{}-{}",
        std::process::id(),
        N.fetch_add(1, Ordering::Relaxed)
    ));
    fs::create_dir_all(&dir).unwrap();
    dir
}
fn context(root: PathBuf) -> ScanContext {
    // Only the crypto rules: a rule file of another Engine cannot break these tests.
    let pack = RulePack::load(&LoadOptions {
        skip_builtin: true,
        user_dir: Some(PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../rules/crypto")),
        ..LoadOptions::default()
    })
    .unwrap_or_else(|e| panic!("{e}"));
    let selected: BTreeSet<String> = pack.rules().iter().map(|r| r.meta.id.clone()).collect();
    ScanContext {
        walk: Default::default(),
        progress: None,
        settings: Arc::new(Settings::defaults(None)),
        rules: Arc::new(pack),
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
fn meta(path: &str, size: usize) -> FileMeta {
    FileMeta {
        path: RelPath::parse(path).unwrap(),
        size: size as u64,
        binary: false,
        minified: false,
        vendored: false,
        generated: false,
    }
}
fn file(path: &str, text: &str) -> FileInput {
    FileInput {
        meta: meta(path, text.len()),
        abs_path: PathBuf::from(path),
        content: Arc::from(text.as_bytes()),
    }
}
/// Rule ids and severities found in one source file.
fn scan(path: &str, text: &str) -> Vec<(String, Severity)> {
    let ctx = context(PathBuf::from("."));
    let e = CryptoEngine::new();
    e.prepare(&ctx).unwrap();
    let mut sink = BufferSink::default();
    e.scan_file(
        &ctx,
        &file(path, text),
        &Budget::new(Duration::from_secs(60)),
        &mut sink,
    )
    .unwrap();
    let mut out: Vec<_> = sink
        .findings
        .iter()
        .map(|r| (r.finding.rule_id().to_owned(), r.finding.severity()))
        .collect();
    out.sort();
    out
}
fn ids(path: &str, text: &str) -> Vec<String> {
    scan(path, text).into_iter().map(|(id, _)| id).collect()
}
fn java(body: &str) -> String {
    format!(
        "import javax.crypto.Cipher;\nclass A {{\n  static final String ALG = \"AES\";\n  static final String MODE = ALG + \"/ECB/PKCS5Padding\";\n  void f(String dyn) throws Exception {{\n    {body}\n  }}\n}}\n"
    )
}
#[test]
fn weak_hash_in_every_language_is_medium_code_with_crypto_tag() {
    let ctx = context(PathBuf::from("."));
    let e = CryptoEngine::new();
    e.prepare(&ctx).unwrap();
    let mut sink = BufferSink::default();
    e.scan_file(
        &ctx,
        &file(
            "a.py",
            "import hashlib\nhashlib.md5(b'x')\nhashlib.sha256(b'x')\n",
        ),
        &Budget::new(Duration::from_secs(60)),
        &mut sink,
    )
    .unwrap();
    assert_eq!(sink.findings.len(), 1);
    let f = &sink.findings[0].finding;
    assert_eq!(f.rule_id(), "crypto.python.weak-hash");
    assert_eq!(f.severity(), Severity::Medium);
    assert_eq!(f.kind(), Kind::Code);
    assert!(f.tags().contains("crypto") && f.tags().contains("CWE-327"));
    assert_eq!(f.engines(), &BTreeSet::from([EngineName::Crypto]));
    assert_eq!((f.start_line(), f.end_line()), (2, 2));
    assert!(
        matches!(f.details(), Details::Code(d) if d.language == "python" && d.trace.is_empty())
    );
    assert_eq!(
        ids(
            "a.go",
            "package a\nimport \"crypto/md5\"\nfunc f(b []byte) { md5.Sum(b) }\n"
        ),
        ["crypto.go.weak-hash"]
    );
    assert_eq!(
        ids(
            "a.js",
            "const crypto = require('crypto');\ncrypto.createHash('sha1');\n"
        ),
        ["crypto.javascript.weak-hash"]
    );
    assert_eq!(
        ids(
            "a.ts",
            "import crypto from 'crypto';\ncrypto.createHash(\"md5\");\n"
        ),
        ["crypto.javascript.weak-hash"]
    );
    assert_eq!(
        ids(
            "A.java",
            "import java.security.MessageDigest;\nclass A { void f() throws Exception { MessageDigest.getInstance(\"MD5\"); } }\n"
        ),
        ["crypto.java.weak-hash"]
    );
}
#[test]
fn java_transformation_is_parsed_and_constants_are_folded() {
    let hit = |body: &str| ids("A.java", &java(body));
    assert_eq!(
        hit("Cipher.getInstance(\"AES/ECB/PKCS5Padding\");"),
        ["crypto.java.weak-cipher-or-mode"]
    );
    assert_eq!(
        hit("Cipher.getInstance(\"AES\");"),
        ["crypto.java.weak-cipher-or-mode"]
    );
    assert_eq!(
        hit("Cipher.getInstance(\"DES/CBC/PKCS5Padding\");"),
        ["crypto.java.weak-cipher-or-mode"]
    );
    assert_eq!(
        hit("Cipher.getInstance(\"PBEWithMD5AndDES\");"),
        ["crypto.java.weak-cipher-or-mode"]
    );
    // Constant and concatenation resolved in the same file.
    assert_eq!(
        hit("Cipher.getInstance(MODE);"),
        ["crypto.java.weak-cipher-or-mode"]
    );
    assert_eq!(
        hit("Cipher.getInstance(ALG + \"/ECB/NoPadding\");"),
        ["crypto.java.weak-cipher-or-mode"]
    );
    // Not reported.
    assert!(hit("Cipher.getInstance(\"RSA/ECB/PKCS1Padding\");").is_empty());
    assert!(hit("Cipher.getInstance(\"AES/GCM/NoPadding\");").is_empty());
    assert!(hit("Cipher.getInstance(dyn);").is_empty());
    assert!(hit("Cipher.getInstance(\"ChaCha20-Poly1305\");").is_empty());
}
#[test]
fn rsa_key_size_below_2048_is_high_and_unresolved_sizes_never_match() {
    let py = |n: &str| {
        scan(
            "a.py",
            &format!(
                "from cryptography.hazmat.primitives.asymmetric import rsa\nk = rsa.generate_private_key(public_exponent=65537, key_size={n})\n"
            ),
        )
    };
    assert!(py("1024").contains(&("crypto.python.rsa-small-key".to_owned(), Severity::High)));
    assert!(
        !ids(
            "a.py",
            "from Crypto.PublicKey import RSA\nRSA.generate(2048)\n"
        )
        .contains(&"crypto.python.rsa-small-key".to_owned())
    );
    assert!(
        !py("2048")
            .iter()
            .any(|(id, _)| id.ends_with("rsa-small-key"))
    );
    assert!(
        !py("size")
            .iter()
            .any(|(id, _)| id.ends_with("rsa-small-key"))
    );
    assert!(
        ids(
            "a.go",
            "package a\nimport \"crypto/rsa\"\nfunc f() { rsa.GenerateKey(r, 512) }\n"
        )
        .contains(&"crypto.go.rsa-small-key".to_owned())
    );
    assert!(
        !ids(
            "a.go",
            "package a\nimport \"crypto/rsa\"\nfunc f() { rsa.GenerateKey(r, 4096) }\n"
        )
        .contains(&"crypto.go.rsa-small-key".to_owned())
    );
    let j = |g: &str, n: u32| {
        ids(
            "A.java",
            &format!(
                "import java.security.KeyPairGenerator;\nclass A {{ void f() throws Exception {{ KeyPairGenerator g = KeyPairGenerator.getInstance(\"{g}\"); g.initialize({n}); }} }}\n"
            ),
        )
    };
    assert!(j("RSA", 1024).contains(&"crypto.java.rsa-small-key".to_owned()));
    assert!(!j("EC", 256).contains(&"crypto.java.rsa-small-key".to_owned()));
    let js = |n: u32| {
        ids(
            "a.js",
            &format!(
                "const crypto = require('crypto');\ncrypto.generateKeyPairSync('rsa', {{ modulusLength: {n} }});\n"
            ),
        )
    };
    assert!(js(1024).contains(&"crypto.javascript.rsa-small-key".to_owned()));
    assert!(!js(2048).contains(&"crypto.javascript.rsa-small-key".to_owned()));
}
#[test]
fn weak_ciphers_ecb_and_hardcoded_values() {
    let cipher = |name: &str| {
        ids(
            "a.js",
            &format!(
                "const crypto = require('crypto');\ncrypto.createCipheriv('{name}', key, iv);\n"
            ),
        )
    };
    for weak in ["des-ede3-cbc", "aes-128-ecb", "rc4", "bf-cbc"] {
        assert!(
            cipher(weak).contains(&"crypto.javascript.weak-cipher-or-mode".to_owned()),
            "{weak}"
        );
    }
    assert!(!cipher("aes-256-gcm").contains(&"crypto.javascript.weak-cipher-or-mode".to_owned()));
    let s = scan(
        "a.py",
        "from Crypto.Cipher import AES\nAES.new(b'0123456789abcdef', AES.MODE_ECB)\n",
    );
    assert!(s.contains(&("crypto.python.ecb-mode".to_owned(), Severity::Medium)));
    assert!(s.contains(&(
        "crypto.python.hardcoded-iv-or-key".to_owned(),
        Severity::High
    )));
    let ok = ids(
        "a.py",
        "from Crypto.Cipher import AES\nAES.new(key, AES.MODE_GCM)\n",
    );
    assert!(ok.is_empty(), "{ok:?}");
    assert!(ids("A.java", "class A { void f() { new SecretKeySpec(\"0123456789abcdef\".getBytes(), \"AES\"); } }\n").contains(&"crypto.java.hardcoded-iv-or-key".to_owned()));
    assert!(
        !ids(
            "A.java",
            "class A { void f() { new SecretKeySpec(keyBytes, \"AES\"); } }\n"
        )
        .contains(&"crypto.java.hardcoded-iv-or-key".to_owned())
    );
    assert!(ids("a.go", "package a\nimport \"crypto/aes\"\nfunc f() { aes.NewCipher([]byte(\"0123456789abcdef\")) }\n").contains(&"crypto.go.hardcoded-iv-or-key".to_owned()));
    assert!(
        !ids(
            "a.go",
            "package a\nimport \"crypto/aes\"\nfunc f(k []byte) { aes.NewCipher(k) }\n"
        )
        .contains(&"crypto.go.hardcoded-iv-or-key".to_owned())
    );
    assert!(ids("a.js", "const crypto = require('crypto');\ncrypto.createCipheriv('aes-256-cbc', 'sixteen byte key sixteen byte ke', iv);\n").contains(&"crypto.javascript.hardcoded-iv-or-key".to_owned()));
    assert!(
        !ids(
            "a.js",
            "const crypto = require('crypto');\ncrypto.createCipheriv('aes-256-cbc', key, iv);\n"
        )
        .contains(&"crypto.javascript.hardcoded-iv-or-key".to_owned())
    );
}
#[test]
fn inventory_is_info_with_algorithm_and_key_size() {
    let ctx = context(PathBuf::from("."));
    let e = CryptoEngine::new();
    e.prepare(&ctx).unwrap();
    let mut sink = BufferSink::default();
    let src = "from cryptography.hazmat.primitives.asymmetric import rsa, ec\nk = rsa.generate_private_key(public_exponent=65537, key_size=3072)\nc = ec.generate_private_key(ec.SECP256R1())\n";
    e.scan_file(
        &ctx,
        &file("a.py", src),
        &Budget::new(Duration::from_secs(60)),
        &mut sink,
    )
    .unwrap();
    assert_eq!(sink.findings.len(), 2);
    let ev: Vec<&str> = sink.findings.iter().map(|f| f.finding.evidence()).collect();
    assert!(
        ev.iter().any(|e| e.starts_with("RSA, 3072 bits:")),
        "{ev:?}"
    );
    assert!(ev.iter().any(|e| e.starts_with("ECDSA:")), "{ev:?}");
    for f in &sink.findings {
        assert_eq!(f.finding.severity(), Severity::Info);
        assert!(f.finding.tags().contains("pqc-inventory") && f.finding.tags().contains("crypto"));
    }
    // A call nested in another matching call is reported once, as the outer.
    let nested = ids(
        "a.go",
        "package a\nimport \"crypto/rsa\"\nfunc f() { rsa.SignPSS(r, rsa.GenerateKey(r, 2048)) }\n",
    );
    assert_eq!(nested, ["crypto.go.inventory"]);
}
#[test]
fn interest_and_languages() {
    let e = CryptoEngine::new();
    assert_eq!(e.wants(&meta("a.py", 0)), Interest::Text);
    assert_eq!(e.wants(&meta("a.txt", 0)), Interest::Skip);
    let mut m = meta("a.js", 0);
    m.minified = true;
    assert_eq!(e.wants(&m), Interest::Skip);
    assert!(ids("a.rb", "hashlib.md5(x)\n").is_empty());
    // Python rules do not fire on JavaScript.
    assert!(ids("a.js", "hashlib.md5(x)\n").is_empty());
}
#[test]
fn weak_curves_in_source_are_high_and_strong_curves_are_not() {
    let py = |c: &str| {
        scan(
            "a.py",
            &format!(
                "from cryptography.hazmat.primitives.asymmetric import ec\nk = ec.generate_private_key(ec.{c}())\n"
            ),
        )
    };
    assert!(
        py("SECP192R1")
            .iter()
            .any(|(id, s)| id == "crypto.python.weak-curve" && *s == Severity::High)
    );
    assert!(
        !py("SECP256R1")
            .iter()
            .any(|(id, _)| id.ends_with("weak-curve"))
    );
    let j = |c: &str| {
        ids(
            "A.java",
            &java(&format!("Object o = new ECGenParameterSpec(\"{c}\");")),
        )
    };
    for weak in [
        "secp160r1",
        "secp192r1",
        "prime192v1",
        "sect163k1",
        "brainpoolP192r1",
    ] {
        assert!(
            j(weak).contains(&"crypto.java.weak-curve".to_owned()),
            "{weak}"
        );
    }
    for ok in ["secp256r1", "secp224r1", "secp384r1", "brainpoolP256r1"] {
        assert!(
            !j(ok).contains(&"crypto.java.weak-curve".to_owned()),
            "{ok}"
        );
    }
    let js = |c: &str| {
        ids(
            "a.js",
            &format!("const crypto = require('crypto');\ncrypto.createECDH('{c}');\n"),
        )
    };
    assert!(js("secp160k1").contains(&"crypto.javascript.weak-curve".to_owned()));
    assert!(!js("prime256v1").contains(&"crypto.javascript.weak-curve".to_owned()));
}
// ---- certificates and keys ----
fn der(tag: u8, content: &[u8]) -> Vec<u8> {
    let mut out = vec![tag];
    if content.len() < 128 {
        out.push(content.len() as u8);
    } else if content.len() < 65536 {
        out.extend([0x82, (content.len() >> 8) as u8, content.len() as u8]);
    } else {
        unreachable!()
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
fn int_bytes(bits: usize) -> Vec<u8> {
    // A dummy positive integer with exactly `bits` bits, top bit set.
    let bytes = bits.div_ceil(8);
    let mut v = vec![0xa5u8; bytes];
    let top = bits - (bytes - 1) * 8;
    v[0] = ((1u16 << top) - 1) as u8 | (1 << (top - 1));
    if v[0] & 0x80 != 0 {
        v.insert(0, 0);
    }
    der(0x02, &v)
}
const RSA_OID: &str = "1.2.840.113549.1.1.1";
fn alg(o: &str) -> Vec<u8> {
    der(0x30, &[oid(o), der(0x05, &[])].concat())
}
fn rsa_pub_body(bits: usize) -> Vec<u8> {
    der(0x30, &[int_bytes(bits), der(0x02, &[1, 0, 1])].concat())
}
fn spki_rsa(bits: usize) -> Vec<u8> {
    let key = [vec![0u8], rsa_pub_body(bits)].concat();
    der(0x30, &[alg(RSA_OID), der(0x03, &key)].concat())
}
fn cert(sig_oid: &str, not_after: &str, spki: &[u8]) -> Vec<u8> {
    let name = der(0x30, &[]);
    let validity = der(
        0x30,
        &[der(0x17, b"200101000000Z"), der(0x17, not_after.as_bytes())].concat(),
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
fn b64(data: &[u8]) -> String {
    const T: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut s = String::new();
    for c in data.chunks(3) {
        let n = (u32::from(c[0]) << 16)
            | (u32::from(*c.get(1).unwrap_or(&0)) << 8)
            | u32::from(*c.get(2).unwrap_or(&0));
        for i in 0..4 {
            if i <= c.len() {
                s.push(T[((n >> (18 - 6 * i)) & 63) as usize] as char);
            } else {
                s.push('=');
            }
        }
    }
    s
}
fn pem(tag: &str, data: &[u8]) -> String {
    let b = b64(data);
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
const SHA256_RSA: &str = "1.2.840.113549.1.1.11";
const SHA1_RSA: &str = "1.2.840.113549.1.1.5";
const MD5_RSA: &str = "1.2.840.113549.1.1.4";
/// Unix seconds of a date at 00:00:00 UTC.
fn at(y: i64, m: i64, d: i64) -> i64 {
    // Days from civil, computed here so the test does not reuse the code under test.
    let (y, m) = if m <= 2 { (y - 1, m + 12) } else { (y, m) };
    let days = 365 * y + y / 4 - y / 100 + y / 400 + (153 * (m - 3) + 2) / 5 + d - 719_469;
    days * 86_400
}
type Found = (Vec<(String, String, Severity)>, Vec<(String, String)>);
/// Runs `wants` and `finish` over a target directory holding the given files.
fn material(now: i64, files: &[(&str, &[u8])]) -> Found {
    let dir = temp_dir();
    for (name, bytes) in files {
        let p = dir.join(name);
        fs::create_dir_all(p.parent().unwrap()).unwrap();
        fs::write(p, bytes).unwrap();
    }
    let ctx = context(dir);
    let e = CryptoEngine::with_now(now);
    e.prepare(&ctx).unwrap();
    for (name, bytes) in files {
        assert_eq!(e.wants(&meta(name, bytes.len())), Interest::Skip);
    }
    let mut sink = BufferSink::default();
    e.finish(&ctx, &mut sink).unwrap();
    let mut f: Vec<_> = sink
        .findings
        .iter()
        .map(|r| {
            (
                r.finding.file().as_str().to_owned(),
                r.finding.rule_id().to_owned(),
                r.finding.severity(),
            )
        })
        .collect();
    f.sort();
    let mut w: Vec<_> = sink
        .warnings
        .iter()
        .map(|w| {
            (
                w.code.clone(),
                w.file
                    .as_ref()
                    .map(|f| f.as_str().to_owned())
                    .unwrap_or_default(),
            )
        })
        .collect();
    w.sort();
    (f, w)
}
fn rules(f: &Found, file: &str) -> Vec<String> {
    // Sorted by rule id.
    f.0.iter()
        .filter(|(p, _, _)| p == file)
        .map(|(_, r, _)| r.clone())
        .collect()
}
const X509_EXPIRED: &str = "crypto.x509.expired-certificate";
const X509_SIG: &str = "crypto.x509.weak-signature";
const X509_SMALL: &str = "crypto.x509.rsa-small-key";
const X509_INV: &str = "crypto.x509.inventory";
#[test]
fn expired_certificate_is_medium_and_equal_is_not_expired() {
    let c = cert(SHA256_RSA, "230101000000Z", &spki_rsa(2048));
    let now = at(2023, 1, 1);
    // notAfter == now: not expired. One second later: expired.
    let eq = material(now, &[("a.der", &c)]);
    assert_eq!(rules(&eq, "a.der"), [X509_INV]);
    let late = material(now + 1, &[("a.der", &c)]);
    assert_eq!(rules(&late, "a.der"), [X509_EXPIRED, X509_INV]);
    assert!(
        late.0
            .iter()
            .any(|(_, r, s)| r == X509_EXPIRED && *s == Severity::Medium)
    );
    // PEM form gives the same result.
    let p = pem("CERTIFICATE", &c);
    let late = material(now + 1, &[("b.pem", p.as_bytes())]);
    assert_eq!(rules(&late, "b.pem"), [X509_EXPIRED, X509_INV]);
}
#[test]
fn weak_signature_and_small_rsa_key() {
    let now = at(2020, 6, 1);
    let sha1 = cert(SHA1_RSA, "300101000000Z", &spki_rsa(2048));
    let md5 = cert(MD5_RSA, "300101000000Z", &spki_rsa(2048));
    let small = cert(SHA256_RSA, "300101000000Z", &spki_rsa(1024));
    let ok = cert(SHA256_RSA, "300101000000Z", &spki_rsa(2048));
    let r = material(
        now,
        &[
            ("sha1.crt", &sha1),
            ("md5.cer", &md5),
            ("small.der", &small),
            ("ok.crt", &ok),
        ],
    );
    assert_eq!(rules(&r, "sha1.crt"), [X509_INV, X509_SIG]);
    assert_eq!(rules(&r, "md5.cer"), [X509_INV, X509_SIG]);
    assert_eq!(rules(&r, "small.der"), [X509_INV, X509_SMALL]);
    assert_eq!(rules(&r, "ok.crt"), [X509_INV]);
    assert!(
        r.0.iter()
            .any(|(f, id, s)| f == "small.der" && id == X509_SMALL && *s == Severity::High)
    );
    assert!(
        r.0.iter()
            .any(|(f, id, s)| f == "sha1.crt" && id == X509_SIG && *s == Severity::Medium)
    );
    assert!(r.1.is_empty());
}
#[test]
fn rsa_keys_in_every_pem_form_report_their_size_only() {
    let now = at(2020, 6, 1);
    let pub1 = pem("RSA PUBLIC KEY", &rsa_pub_body(1024));
    let spki = pem("PUBLIC KEY", &spki_rsa(1536));
    let pkcs1 = pem(
        "RSA PRIVATE KEY",
        &der(
            0x30,
            &[
                der(0x02, &[0]),
                int_bytes(1024),
                der(0x02, &[1, 0, 1]),
                int_bytes(512),
            ]
            .concat(),
        ),
    );
    let pkcs8_body = der(
        0x30,
        &[der(0x02, &[0]), int_bytes(768), der(0x02, &[1, 0, 1])].concat(),
    );
    let pkcs8 = pem(
        "PRIVATE KEY",
        &der(
            0x30,
            &[der(0x02, &[0]), alg(RSA_OID), der(0x04, &pkcs8_body)].concat(),
        ),
    );
    let strong = pem("PUBLIC KEY", &spki_rsa(3072));
    let r = material(
        now,
        &[
            ("p1.pem", pub1.as_bytes()),
            ("p2.pub", spki.as_bytes()),
            ("p3.key", pkcs1.as_bytes()),
            ("p4.key", pkcs8.as_bytes()),
            ("p5.pem", strong.as_bytes()),
        ],
    );
    for f in ["p1.pem", "p2.pub", "p3.key", "p4.key"] {
        assert_eq!(rules(&r, f), [X509_INV, X509_SMALL], "{f}");
    }
    assert_eq!(rules(&r, "p5.pem"), [X509_INV]);
    // Private key evidence names the algorithm and size, nothing else.
    let dir = temp_dir();
    fs::write(dir.join("k.key"), pkcs1.as_bytes()).unwrap();
    let ctx = context(dir);
    let e = CryptoEngine::with_now(now);
    e.prepare(&ctx).unwrap();
    e.wants(&meta("k.key", 1));
    let mut sink = BufferSink::default();
    e.finish(&ctx, &mut sink).unwrap();
    for f in &sink.findings {
        assert!(
            f.finding
                .evidence()
                .starts_with("private key, RSA 1024 bits"),
            "{}",
            f.finding.evidence()
        );
        assert_eq!(f.finding.start_line(), 1);
    }
}
#[test]
fn ec_dsa_and_edwards_keys_are_inventoried_not_flagged() {
    let now = at(2020, 6, 1);
    let ec_spki = der(
        0x30,
        &[
            der(
                0x30,
                &[oid("1.2.840.10045.2.1"), oid("1.2.840.10045.3.1.7")].concat(),
            ),
            der(0x03, &[0, 4, 1, 2, 3]),
        ]
        .concat(),
    );
    let ed = der(
        0x30,
        &[alg("1.3.101.112"), der(0x03, &[0, 9, 9, 9])].concat(),
    );
    let sec1 = der(
        0x30,
        &[
            der(0x02, &[1]),
            der(0x04, &[7; 32]),
            der(0xa0, &oid("1.3.132.0.34")),
        ]
        .concat(),
    );
    let dsa = der(0x30, &[der(0x02, &[0]), int_bytes(1024)].concat());
    let r = material(
        now,
        &[
            ("ec.pem", pem("PUBLIC KEY", &ec_spki).as_bytes()),
            ("ed.der", &ed),
            ("sec1.key", pem("EC PRIVATE KEY", &sec1).as_bytes()),
            ("dsa.key", pem("DSA PRIVATE KEY", &dsa).as_bytes()),
        ],
    );
    for f in ["ec.pem", "ed.der", "sec1.key", "dsa.key"] {
        assert_eq!(rules(&r, f), [X509_INV], "{f}");
    }
    assert!(r.1.is_empty());
}
#[test]
fn unparsable_files_warn_and_known_skips_do_not() {
    let now = at(2020, 6, 1);
    let good = cert(SHA256_RSA, "300101000000Z", &spki_rsa(2048));
    let truncated = &good[..good.len() / 2];
    let multi = format!(
        "{}-----BEGIN CERTIFICATE-----
!!!!
-----END CERTIFICATE-----
{}",
        pem("CERTIFICATE", &good),
        pem("PUBLIC KEY", &spki_rsa(1024))
    );
    let malformed_then_valid = format!(
        "-----BEGIN CERTIFICATE-----
!!!!
-----END CERTIFICATE-----
{}",
        pem("CERTIFICATE", &good)
    );
    let r = material(
        now,
        &[
            (
                "junk.key",
                b"this is not a key
",
            ),
            ("trunc.der", truncated),
            ("trunc.pem", pem("CERTIFICATE", truncated).as_bytes()),
            ("empty.pem", b""),
            (
                "enc.key",
                b"-----BEGIN ENCRYPTED PRIVATE KEY-----
AAAA
-----END ENCRYPTED PRIVATE KEY-----
",
            ),
            (
                "rfc1423.key",
                b"-----BEGIN RSA PRIVATE KEY-----
Proc-Type: 4,ENCRYPTED
DEK-Info: AES-128-CBC,00

AAAA
-----END RSA PRIVATE KEY-----
",
            ),
            (
                "req.pem",
                b"-----BEGIN CERTIFICATE REQUEST-----
AAAA
-----END CERTIFICATE REQUEST-----
",
            ),
            (
                "id_rsa.pub",
                b"ssh-rsa AAAAB3NzaC1yc2E user@host
",
            ),
            ("multi.pem", multi.as_bytes()),
            ("mv.pem", malformed_then_valid.as_bytes()),
            (
                "unterminated.pem",
                b"-----BEGIN CERTIFICATE-----
AAAA
",
            ),
        ],
    );
    let warned: Vec<&str> = r.1.iter().map(|(_, f)| f.as_str()).collect();
    assert_eq!(
        warned,
        ["junk.key", "trunc.der", "trunc.pem", "unterminated.pem"]
    );
    assert!(r.1.iter().all(|(c, _)| c == "crypto_parse_failed"));
    for f in [
        "empty.pem",
        "enc.key",
        "rfc1423.key",
        "req.pem",
        "id_rsa.pub",
    ] {
        assert!(rules(&r, f).is_empty(), "{f}");
    }
    // A bad block does not hide the good ones.
    assert_eq!(rules(&r, "multi.pem"), [X509_INV, X509_INV, X509_SMALL]);
    assert_eq!(rules(&r, "mv.pem"), [X509_INV]);
}
#[test]
fn certificate_and_key_in_one_file_get_their_own_lines() {
    let c = cert(SHA1_RSA, "300101000000Z", &spki_rsa(2048));
    let both = format!(
        "{}{}",
        pem("CERTIFICATE", &c),
        pem("PUBLIC KEY", &spki_rsa(1024))
    );
    let dir = temp_dir();
    fs::write(dir.join("bundle.pem"), &both).unwrap();
    let ctx = context(dir);
    let e = CryptoEngine::with_now(at(2020, 6, 1));
    e.prepare(&ctx).unwrap();
    e.wants(&meta("bundle.pem", 1));
    let mut sink = BufferSink::default();
    e.finish(&ctx, &mut sink).unwrap();
    let small = sink
        .findings
        .iter()
        .find(|f| f.finding.rule_id() == X509_SMALL)
        .unwrap();
    let sig = sink
        .findings
        .iter()
        .find(|f| f.finding.rule_id() == X509_SIG)
        .unwrap();
    assert_eq!(sig.finding.start_line(), 1);
    assert!(small.finding.start_line() > 1);
    assert!(
        matches!(small.finding.details(), Details::Code(d) if d.language == "x509" && d.trace.is_empty())
    );
    assert!(small.finding.tags().contains("crypto"));
}
#[cfg(unix)]
#[test]
fn symlinked_candidates_are_not_followed() {
    let dir = temp_dir();
    let outside = temp_dir();
    let c = cert(SHA1_RSA, "200101000000Z", &spki_rsa(1024));
    fs::write(outside.join("real.der"), &c).unwrap();
    std::os::unix::fs::symlink(outside.join("real.der"), dir.join("link.der")).unwrap();
    let ctx = context(dir);
    let e = CryptoEngine::with_now(at(2021, 1, 1));
    e.prepare(&ctx).unwrap();
    e.wants(&meta("link.der", 1));
    let mut sink = BufferSink::default();
    e.finish(&ctx, &mut sink).unwrap();
    assert!(sink.findings.is_empty() && sink.warnings.is_empty());
}
const X509_CURVE: &str = "crypto.x509.weak-curve";
fn ec_spki(curve_oid: &str) -> Vec<u8> {
    der(
        0x30,
        &[
            der(0x30, &[oid("1.2.840.10045.2.1"), oid(curve_oid)].concat()),
            der(0x03, &[0, 4, 1, 2, 3]),
        ]
        .concat(),
    )
}
#[test]
fn curves_below_112_bits_of_security_are_high_and_others_are_not() {
    let now = at(2020, 6, 1);
    let weak = [
        ("a.der", "1.3.132.0.8"),          // secp160r1
        ("b.der", "1.2.840.10045.3.1.1"),  // P-192
        ("c.der", "1.3.36.3.3.2.8.1.1.3"), // brainpoolP192r1
    ];
    let strong = [
        ("d.der", "1.3.132.0.33"),        // P-224
        ("e.der", "1.2.840.10045.3.1.7"), // P-256
        ("f.der", "1.3.132.0.10"),        // secp256k1
        ("g.der", "1.3.132.0.35"),        // P-521
    ];
    let files: Vec<(&str, Vec<u8>)> = weak
        .iter()
        .chain(strong.iter())
        .map(|(n, o)| (*n, ec_spki(o)))
        .collect();
    let refs: Vec<(&str, &[u8])> = files.iter().map(|(n, b)| (*n, b.as_slice())).collect();
    let r = material(now, &refs);
    for (n, _) in weak {
        assert_eq!(rules(&r, n), [X509_INV, X509_CURVE], "{n}");
    }
    for (n, _) in strong {
        assert_eq!(rules(&r, n), [X509_INV], "{n}");
    }
    assert!(
        r.0.iter()
            .any(|(_, id, s)| id == X509_CURVE && *s == Severity::High)
    );
    // The same weak curve inside a certificate is found too.
    let c = cert(SHA256_RSA, "300101000000Z", &ec_spki("1.3.132.0.8"));
    let r = material(now, &[("w.crt", &c)]);
    assert_eq!(rules(&r, "w.crt"), [X509_INV, X509_CURVE]);
}
fn collect_assets(now: i64, files: &[(&str, &[u8])]) -> Vec<bellu_scan_finding::CryptoAsset> {
    let dir = temp_dir();
    for (name, bytes) in files {
        fs::write(dir.join(name), bytes).unwrap();
    }
    let ctx = context(dir);
    let e = CryptoEngine::with_now(now);
    e.prepare(&ctx).unwrap();
    for (name, bytes) in files {
        e.wants(&meta(name, bytes.len()));
    }
    let mut sink = BufferSink::default();
    e.finish(&ctx, &mut sink).unwrap();
    let store = ArtifactStore::default();
    for a in sink.artifacts {
        store.add(a);
    }
    bellu_scan_finding::merge_crypto_assets(store.crypto_assets())
}
#[test]
fn certificates_and_keys_become_assets_with_a_shared_key_identity() {
    use bellu_scan_finding::{CryptoAssetKind, CryptoFormat};
    let now = at(2020, 6, 1);
    let spki = spki_rsa(2048);
    let c = cert(SHA256_RSA, "300101000000Z", &spki);
    let pub_pem = pem("PUBLIC KEY", &spki);
    let other = pem("PUBLIC KEY", &spki_rsa(3072));
    let assets = collect_assets(
        now,
        &[
            ("c.crt", &c),
            ("k.pub", pub_pem.as_bytes()),
            ("o.pem", other.as_bytes()),
        ],
    );
    assert_eq!(assets.len(), 3, "{assets:#?}");
    let cert_asset = assets
        .iter()
        .find(|a| a.kind == CryptoAssetKind::Certificate)
        .unwrap();
    assert_eq!(cert_asset.format, CryptoFormat::Der);
    assert_eq!(cert_asset.algorithm, "RSA");
    assert_eq!(cert_asset.key_bits, Some(2048));
    assert_eq!(cert_asset.oid.as_deref(), Some(RSA_OID));
    assert_eq!(
        cert_asset.signature_algorithm.as_deref(),
        Some("sha256WithRSAEncryption")
    );
    assert_eq!(cert_asset.signature_oid.as_deref(), Some(SHA256_RSA));
    assert_eq!(
        cert_asset.not_after.as_deref(),
        Some("2030-01-01T00:00:00Z")
    );
    assert!(cert_asset.quantum_vulnerable);
    // The certificate's key and the PUBLIC KEY block of the same key share a digest.
    let key = assets
        .iter()
        .find(|a| a.kind == CryptoAssetKind::PublicKey && a.key_bits == Some(2048))
        .unwrap();
    assert_eq!(key.key_digest, cert_asset.key_digest);
    assert!(key.key_digest.as_deref().is_some_and(|d| d.len() == 64));
    // Nothing of a subject, issuer or serial number is in the asset.
    let text = serde_json::to_string(&assets).unwrap();
    assert!(!text.contains("subject") && !text.contains("issuer") && !text.contains("serial"));
}
#[test]
fn private_keys_have_no_digest_and_never_merge() {
    use bellu_scan_finding::CryptoAssetKind;
    let body = |bits| {
        der(
            0x30,
            &[der(0x02, &[0]), int_bytes(bits), der(0x02, &[1, 0, 1])].concat(),
        )
    };
    let a = pem("RSA PRIVATE KEY", &body(2048));
    let assets = collect_assets(
        at(2020, 1, 1),
        &[("a.key", a.as_bytes()), ("b.key", a.as_bytes())],
    );
    let private: Vec<_> = assets
        .iter()
        .filter(|x| x.kind == CryptoAssetKind::PrivateKey)
        .collect();
    assert_eq!(private.len(), 2);
    assert!(
        private
            .iter()
            .all(|x| x.key_digest.is_none() && x.key_bits == Some(2048))
    );
}
#[test]
fn dsa_key_size_is_read_from_the_public_parameters() {
    let params = der(
        0x30,
        &[int_bytes(2048), int_bytes(256), int_bytes(2048)].concat(),
    );
    let spki = der(
        0x30,
        &[
            der(0x30, &[oid("1.2.840.10040.4.1"), params].concat()),
            der(0x03, &[0, 2, 1, 5]),
        ]
        .concat(),
    );
    let assets = collect_assets(at(2020, 1, 1), &[("d.der", &spki)]);
    assert_eq!(assets[0].algorithm, "DSA");
    assert_eq!(assets[0].key_bits, Some(2048));
}
#[test]
fn quantum_vulnerable_table_cites_public_standards() {
    use bellu_scan_finding::{CRYPTO_ALGORITHMS, algorithm_info};
    // Requirement 29.6 names five algorithms; each is in the table.
    for n in ["RSA", "DSA", "ECDSA", "ECDH", "DH"] {
        assert!(
            algorithm_info(n).is_some_and(|i| i.quantum_vulnerable),
            "{n}"
        );
    }
    // Every key algorithm the parser can return has a quantum-vulnerable row.
    for n in [
        "RSA", "EC", "DSA", "Ed25519", "Ed448", "X25519", "X448", "DH",
    ] {
        assert!(
            algorithm_info(n).is_some_and(|i| i.quantum_vulnerable),
            "{n}"
        );
    }
    for i in CRYPTO_ALGORITHMS {
        assert!(
            ["RFC", "FIPS", "NIST"]
                .iter()
                .any(|p| i.standard.contains(p)),
            "{} cites no standard",
            i.name
        );
        if i.quantum_vulnerable {
            assert!(i.standard.contains("NIST IR 8547"), "{}", i.name);
        }
    }
    // The source table agrees with the shared one.
    for a in bellu_scan_crypto::ALGORITHMS {
        assert!(a.info().is_some(), "{}", a.name);
    }
}
mod fuzz {
    use super::*;
    use bellu_scan_crypto::{Parsed, parse_material};
    use proptest::prelude::*;
    proptest! {
        /// Parsing any bytes, or any mutation of a valid certificate, never panics.
        #[test]
        fn arbitrary_bytes_never_panic(bytes in proptest::collection::vec(any::<u8>(), 0..512)) {
            let _ = parse_material(&bytes);
        }
        #[test]
        fn mutated_certificate_never_panics(pos in 0usize..400, val in any::<u8>(), cut in 0usize..400) {
            let mut c = cert(SHA1_RSA, "300101000000Z", &spki_rsa(2048));
            let n = pos % c.len();
            c[n] = val;
            c.truncate(c.len().saturating_sub(cut % 8));
            let _ = parse_material(&c);
            let _ = parse_material(pem("CERTIFICATE", &c).as_bytes());
        }
        /// The modulus size read back equals the size that was built.
        #[test]
        fn rsa_size_round_trips(bits in 9usize..4200) {
            let Parsed::Assets(a) = parse_material(&spki_rsa(bits)) else { panic!("not parsed") };
            prop_assert_eq!(a[0].bits, Some(bits as u32));
        }
    }
}
fn pq_spki(alg_oid: &str) -> Vec<u8> {
    der(
        0x30,
        &[der(0x30, &oid(alg_oid)), der(0x03, &[0, 1, 2, 3, 4])].concat(),
    )
}
#[test]
fn post_quantum_keys_are_inventoried_with_their_parameter_set_and_not_as_quantum_vulnerable() {
    use bellu_scan_finding::{Cnsa2Status, CryptoAssetKind, cnsa2_status, nist_quantum_level};
    let now = at(2020, 6, 1);
    let kem = pq_spki("2.16.840.1.101.3.4.4.3"); // ML-KEM-1024
    let dsa = pq_spki("2.16.840.1.101.3.4.3.18"); // ML-DSA-65
    let r = material(now, &[("k.der", &kem), ("d.der", &dsa)]);
    assert_eq!(rules(&r, "k.der"), ["crypto.x509.pq-inventory"]);
    assert_eq!(rules(&r, "d.der"), ["crypto.x509.pq-inventory"]);
    assert!(r.0.iter().all(|(_, _, s)| *s == Severity::Info));
    let assets = collect_assets(now, &[("k.der", &kem), ("d.der", &dsa)]);
    let k = assets.iter().find(|a| a.algorithm == "ML-KEM").unwrap();
    assert_eq!(k.kind, CryptoAssetKind::PublicKey);
    assert_eq!(k.parameter_set.as_deref(), Some("1024"));
    assert!(!k.quantum_vulnerable);
    let d = assets.iter().find(|a| a.algorithm == "ML-DSA").unwrap();
    assert_eq!(d.parameter_set.as_deref(), Some("65"));
    // CNSA 2.0 names ML-KEM-1024 and ML-DSA-87, not ML-DSA-65.
    assert_eq!(
        cnsa2_status("ML-KEM", Some("1024")),
        Some(Cnsa2Status::Approved)
    );
    assert_eq!(
        cnsa2_status("ML-DSA", Some("65")),
        Some(Cnsa2Status::NotApproved)
    );
    assert_eq!(cnsa2_status("RSA", None), Some(Cnsa2Status::Replace));
    assert_eq!(cnsa2_status("SHA-1", None), None);
    assert_eq!(nist_quantum_level("ML-DSA", Some("87")), Some(5));
    assert_eq!(nist_quantum_level("RSA", None), Some(0));
}
#[test]
fn post_quantum_names_in_source_are_info_inventory() {
    let found = scan(
        "a.py",
        "kem = oqs.KeyEncapsulation('ML-KEM-1024')\n# ML-DSA-87 note\nplain = 1\n",
    );
    assert_eq!(
        found,
        [("crypto.source.pq-inventory".to_owned(), Severity::Info)]
    );
    assert!(scan("a.py", "x = 'RSA-2048'\n").is_empty());
}
