//! CycloneDX 1.6 cryptographic bill of materials (Requirements 4.14, 29.12).
//!
//! Every component has type `cryptographic-asset`:
//!
//! * `algorithm`: one per distinct (name, OID, parameters). Algorithms come
//!   from the public-key algorithm of each certificate and key, the signature
//!   algorithm of each certificate, and the source-code inventory Findings
//!   (tag `pqc-inventory` with an `algorithm:` tag).
//! * `certificate`: one per distinct certificate, with `notValidAfter`, the
//!   signature algorithm and the subject public key by reference. Subject,
//!   issuer and serial number are never written.
//! * `related-crypto-material`: one per distinct key. A key found inside a
//!   certificate and in a `PUBLIC KEY` block is one component (same
//!   SubjectPublicKeyInfo digest). A private key is one component per
//!   occurrence and carries no value.
//!
//! The document is a pure function of the Report and of the optional
//! timestamp: components and occurrences are sorted, every `bom-ref` is a
//! hash of the asset key, the `serialNumber` derives from the content, and
//! `metadata.timestamp` is written only when `SOURCE_DATE_EPOCH` is set.
use std::collections::{BTreeMap, BTreeSet};

use bellu_scan_finding::{
    ALGORITHM_TAG_PREFIX, Cnsa2Status, CryptoAsset, CryptoAssetKind, CryptoFormat, Finding,
    KEY_BITS_TAG_PREFIX, PARAMETER_SET_TAG_PREFIX, Report, algorithm_info, cnsa2_status,
    merge_crypto_assets, nist_quantum_level, sha256_hex,
};
use serde_json::{Map, Value, json};

use crate::OutputError;
use crate::cyclonedx::{ROOT_REF, SCHEMA_URI, SPEC_VERSION, serial_number};

/// Environment variable that turns the timestamp on (reproducible builds
/// convention): Unix seconds.
pub const SOURCE_DATE_EPOCH: &str = "SOURCE_DATE_EPOCH";

type Occurrences = BTreeSet<(String, u32)>;

/// One algorithm component.
struct Alg {
    name: String,
    /// Algorithm name without the size or parameter set (`ML-KEM`).
    base: String,
    oid: Option<String>,
    primitive: &'static str,
    parameter_set: Option<String>,
    curve: Option<String>,
    functions: &'static [&'static str],
    quantum: bool,
    occurrences: Occurrences,
}

fn short_hash(key: &str) -> String {
    sha256_hex(key.as_bytes())[..16].to_owned()
}

/// The component name of a key algorithm: `RSA-2048`, `EC-P-256`, `Ed25519`,
/// `ML-KEM-1024`.
fn key_name(a: &CryptoAsset) -> String {
    match (a.key_bits, a.curve.as_deref(), a.parameter_set.as_deref()) {
        (Some(b), _, _) => format!("{}-{b}", a.algorithm),
        (None, Some(c), _) => format!("{}-{c}", a.algorithm),
        (None, None, Some(p)) => format!("{}-{p}", a.algorithm),
        _ => a.algorithm.clone(),
    }
}

fn alg_key(name: &str, oid: Option<&str>) -> String {
    format!("{name}\0{}", oid.unwrap_or(""))
}

fn add_alg(algs: &mut BTreeMap<String, Alg>, alg: Alg) {
    match algs.entry(alg_key(&alg.name, alg.oid.as_deref())) {
        std::collections::btree_map::Entry::Vacant(v) => {
            v.insert(alg);
        }
        std::collections::btree_map::Entry::Occupied(mut o) => {
            o.get_mut().occurrences.extend(alg.occurrences);
        }
    }
}

fn alg_ref(name: &str, oid: Option<&str>) -> String {
    format!("crypto:algorithm:{}", short_hash(&alg_key(name, oid)))
}

fn key_alg(a: &CryptoAsset) -> Alg {
    let info = algorithm_info(&a.algorithm);
    Alg {
        name: key_name(a),
        base: a.algorithm.clone(),
        oid: a
            .oid
            .clone()
            .or_else(|| info.and_then(|i| i.oid.map(str::to_owned))),
        primitive: info.map_or("unknown", |i| i.primitive),
        parameter_set: a
            .key_bits
            .map(|b| b.to_string())
            .or_else(|| a.parameter_set.clone()),
        curve: a.curve.clone(),
        functions: info.map_or(&[], |i| i.functions),
        quantum: a.quantum_vulnerable,
        occurrences: a
            .occurrences
            .iter()
            .map(|o| (o.file.as_str().to_owned(), o.line))
            .collect(),
    }
}

fn signature_alg(a: &CryptoAsset) -> Option<Alg> {
    let oid = a.signature_oid.clone()?;
    let name = a.signature_algorithm.clone().unwrap_or_else(|| oid.clone());
    // `ML-DSA-65`, `SLH-DSA-SHA2-128s`: base algorithm and parameter set.
    let pq = ["ML-DSA", "SLH-DSA"].iter().find_map(|b| {
        name.strip_prefix(b)
            .and_then(|r| r.strip_prefix('-'))
            .map(|p| (*b, p.to_owned()))
    });
    Some(Alg {
        // Every other signature algorithm the writer can name is an RSA,
        // DSA, ECDSA or EdDSA scheme; an unnamed one is not claimed either way.
        quantum: a.signature_algorithm.is_some() && pq.is_none(),
        base: pq
            .as_ref()
            .map_or_else(|| name.clone(), |(b, _)| (*b).to_owned()),
        parameter_set: pq.map(|(_, p)| p),
        name,
        oid: Some(oid),
        primitive: "signature",
        curve: None,
        functions: &["sign", "verify"],
        occurrences: a
            .occurrences
            .iter()
            .map(|o| (o.file.as_str().to_owned(), o.line))
            .collect(),
    })
}

/// Algorithm from a source-code inventory Finding.
fn finding_alg(f: &Finding) -> Option<Alg> {
    if !f.tags().contains("pqc-inventory") {
        return None;
    }
    let name = f
        .tags()
        .iter()
        .find_map(|t| t.strip_prefix(ALGORITHM_TAG_PREFIX))?;
    let bits = f
        .tags()
        .iter()
        .find_map(|t| t.strip_prefix(KEY_BITS_TAG_PREFIX))
        .and_then(|b| b.parse::<u32>().ok());
    let param = f
        .tags()
        .iter()
        .find_map(|t| t.strip_prefix(PARAMETER_SET_TAG_PREFIX))
        .map(str::to_owned)
        .or_else(|| bits.map(|b| b.to_string()));
    let info = algorithm_info(name);
    Some(Alg {
        name: param
            .as_ref()
            .map_or_else(|| name.to_owned(), |p| format!("{name}-{p}")),
        base: name.to_owned(),
        oid: info.and_then(|i| i.oid.map(str::to_owned)),
        primitive: info.map_or("unknown", |i| i.primitive),
        parameter_set: param,
        curve: None,
        functions: info.map_or(&[], |i| i.functions),
        quantum: info.is_none_or(|i| i.quantum_vulnerable),
        occurrences: BTreeSet::from([(f.file().as_str().to_owned(), f.start_line())]),
    })
}

fn occurrences_json(occ: &Occurrences) -> Value {
    json!({ "occurrences": occ.iter()
        .map(|(file, line)| json!({ "location": file, "line": line }))
        .collect::<Vec<_>>() })
}

/// CNSA 2.0 status of a component. A quantum-vulnerable algorithm is
/// `replace` even when the table does not know its name (a signature OID).
fn status(a: &Alg) -> Option<Cnsa2Status> {
    if a.quantum {
        return Some(Cnsa2Status::Replace);
    }
    cnsa2_status(&a.base, a.parameter_set.as_deref())
}

fn algorithm_component(a: &Alg) -> Value {
    let mut props = Map::new();
    props.insert("primitive".into(), json!(a.primitive));
    if let Some(p) = &a.parameter_set {
        props.insert("parameterSetIdentifier".into(), json!(p));
    }
    if let Some(c) = &a.curve {
        props.insert("curve".into(), json!(c));
    }
    if !a.functions.is_empty() {
        props.insert("cryptoFunctions".into(), json!(a.functions));
    }
    // CycloneDX 1.6 `nistQuantumSecurityLevel`: 0 means no security against a
    // quantum computer, 1 to 5 are the NIST categories of FIPS 203 to 205.
    let level = if a.quantum {
        Some(0)
    } else {
        nist_quantum_level(&a.base, a.parameter_set.as_deref())
    };
    if let Some(l) = level {
        props.insert("nistQuantumSecurityLevel".into(), json!(l));
    }
    let mut crypto = Map::new();
    crypto.insert("assetType".into(), json!("algorithm"));
    crypto.insert("algorithmProperties".into(), Value::Object(props));
    if let Some(o) = &a.oid {
        crypto.insert("oid".into(), json!(o));
    }
    let mut c = Map::new();
    c.insert("type".into(), json!("cryptographic-asset"));
    c.insert("bom-ref".into(), json!(alg_ref(&a.name, a.oid.as_deref())));
    c.insert("name".into(), json!(a.name));
    c.insert("cryptoProperties".into(), Value::Object(crypto));
    let mut properties = Vec::new();
    if a.quantum {
        properties.push(json!({ "name": "bellu-scan:quantum-vulnerable", "value": "true" }));
    }
    if algorithm_info(&a.base).is_some_and(|i| i.post_quantum) {
        properties.push(json!({ "name": "bellu-scan:post-quantum", "value": "true" }));
    }
    if let Some(st) = status(a) {
        properties.push(json!({ "name": "bellu-scan:cnsa-2.0", "value": st.as_str() }));
    }
    if !properties.is_empty() {
        c.insert("properties".into(), Value::Array(properties));
    }
    if !a.occurrences.is_empty() {
        c.insert("evidence".into(), occurrences_json(&a.occurrences));
    }
    Value::Object(c)
}

/// A key component under construction.
struct Key {
    name: String,
    private: bool,
    alg_ref: String,
    bits: Option<u32>,
    format: CryptoFormat,
    occurrences: Occurrences,
}

fn key_component(r: &str, k: &Key) -> Value {
    let mut m = Map::new();
    m.insert(
        "type".into(),
        json!(if k.private {
            "private-key"
        } else {
            "public-key"
        }),
    );
    m.insert("algorithmRef".into(), json!(k.alg_ref));
    if let Some(b) = k.bits {
        m.insert("size".into(), json!(b));
    }
    m.insert(
        "format".into(),
        json!(match k.format {
            CryptoFormat::Pem => "PEM",
            CryptoFormat::Der => "DER",
        }),
    );
    json!({
        "type": "cryptographic-asset",
        "bom-ref": r,
        "name": k.name,
        "cryptoProperties": {
            "assetType": "related-crypto-material",
            "relatedCryptoMaterialProperties": Value::Object(m),
        },
        "evidence": occurrences_json(&k.occurrences),
    })
}

fn extension(a: &CryptoAsset) -> Option<String> {
    let file = a.occurrences.first()?.file.as_str();
    let ext = file.rsplit_once('.')?.1.to_ascii_lowercase();
    matches!(ext.as_str(), "pem" | "crt" | "cer" | "der" | "key" | "pub").then_some(ext)
}

/// Unix seconds as `YYYY-MM-DDTHH:MM:SSZ`.
fn timestamp(secs: i64) -> String {
    let days = secs.div_euclid(86_400);
    let rem = secs.rem_euclid(86_400);
    let z = days + 719_468;
    let era = z.div_euclid(146_097);
    let doe = z - era * 146_097;
    let yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = doy - (153 * mp + 2) / 5 + 1;
    let m = if mp < 10 { mp + 3 } else { mp - 9 };
    let y = yoe + era * 400 + i64::from(m <= 2);
    format!(
        "{y:04}-{m:02}-{d:02}T{:02}:{:02}:{:02}Z",
        rem / 3600,
        rem % 3600 / 60,
        rem % 60
    )
}

/// Builds the CBOM. `timestamp_secs` is written as `metadata.timestamp` when
/// present.
pub fn document(report: &Report, timestamp_secs: Option<i64>) -> Value {
    let assets = merge_crypto_assets(report.crypto_assets.clone());
    let mut algs: BTreeMap<String, Alg> = BTreeMap::new();
    let mut keys: BTreeMap<String, Key> = BTreeMap::new();
    let mut certs: Vec<Value> = Vec::new();

    for a in &assets {
        let ka = key_alg(a);
        let key_ref = alg_ref(&ka.name, ka.oid.as_deref());
        let name = ka.name.clone();
        add_alg(&mut algs, ka);
        // Key identity: the SPKI digest, or the first occurrence of a private
        // key, so two private keys never merge.
        let private = a.kind == CryptoAssetKind::PrivateKey;
        let identity = match (&a.key_digest, a.occurrences.first()) {
            (Some(d), _) => format!("spki:{d}"),
            (None, Some(o)) => format!("private:{}:{}:{}", o.file.as_str(), o.line, name),
            (None, None) => format!("private:{name}"),
        };
        let key_bom_ref = format!("crypto:key:{}", short_hash(&identity));
        let occ: Occurrences = a
            .occurrences
            .iter()
            .map(|o| (o.file.as_str().to_owned(), o.line))
            .collect();
        keys.entry(key_bom_ref.clone())
            .and_modify(|k| k.occurrences.extend(occ.iter().cloned()))
            .or_insert(Key {
                name: format!(
                    "{name} {}",
                    if private { "private key" } else { "public key" }
                ),
                private,
                alg_ref: key_ref,
                bits: a.key_bits,
                format: a.format,
                occurrences: occ.clone(),
            });
        if a.kind == CryptoAssetKind::Certificate {
            let sig_ref = signature_alg(a).map(|s| {
                let r = alg_ref(&s.name, s.oid.as_deref());
                add_alg(&mut algs, s);
                r
            });
            let mut props = Map::new();
            if let Some(na) = &a.not_after {
                props.insert("notValidAfter".into(), json!(na));
            }
            if let Some(r) = sig_ref {
                props.insert("signatureAlgorithmRef".into(), json!(r));
            }
            props.insert("subjectPublicKeyRef".into(), json!(key_bom_ref));
            props.insert("certificateFormat".into(), json!("X.509"));
            if let Some(e) = extension(a) {
                props.insert("certificateExtension".into(), json!(e));
            }
            let cert_identity = format!("cert:{}", a.identity());
            certs.push(json!({
                "type": "cryptographic-asset",
                "bom-ref": format!("crypto:certificate:{}", short_hash(&cert_identity)),
                "name": format!("X.509 certificate ({name})"),
                "cryptoProperties": {
                    "assetType": "certificate",
                    "certificateProperties": Value::Object(props),
                },
                "evidence": occurrences_json(&occ),
            }));
        }
    }
    for f in &report.findings {
        // Certificate and key Findings repeat what `crypto_assets` holds.
        if let Some(alg) = finding_alg(f) {
            add_alg(&mut algs, alg);
        }
    }

    let mut components: Vec<Value> = algs.values().map(algorithm_component).collect();
    components.extend(certs);
    components.extend(keys.iter().map(|(r, k)| key_component(r, k)));
    components.sort_by(|a, b| a["bom-ref"].as_str().cmp(&b["bom-ref"].as_str()));
    components.dedup_by(|a, b| a["bom-ref"] == b["bom-ref"]);

    let seed = format!(
        "cbom\0{}\0{}",
        report.target,
        Value::Array(components.clone())
    );
    let count = |f: &dyn Fn(&Alg) -> bool| algs.values().filter(|a| f(a)).count();
    let summary = [
        ("algorithms", count(&|_| true)),
        ("quantum-vulnerable-algorithms", count(&|a| a.quantum)),
        (
            "post-quantum-algorithms",
            count(&|a| algorithm_info(&a.base).is_some_and(|i| i.post_quantum)),
        ),
        (
            "cnsa-2.0-approved-algorithms",
            count(&|a| status(a) == Some(Cnsa2Status::Approved)),
        ),
    ];
    let mut metadata = Map::new();
    if let Some(t) = timestamp_secs {
        metadata.insert("timestamp".into(), json!(timestamp(t)));
    }
    metadata.insert(
        "tools".into(),
        json!({ "components": [{
            "type": "application",
            "name": report.tool.name,
            "version": report.tool.version,
        }] }),
    );
    metadata.insert(
        "properties".into(),
        Value::Array(
            summary
                .iter()
                .map(|(k, n)| json!({ "name": format!("bellu-scan:cbom:{k}"), "value": n.to_string() }))
                .collect(),
        ),
    );
    metadata.insert(
        "component".into(),
        json!({ "type": "application", "bom-ref": ROOT_REF, "name": report.target }),
    );
    json!({
        "$schema": SCHEMA_URI,
        "bomFormat": "CycloneDX",
        "specVersion": SPEC_VERSION,
        "serialNumber": serial_number(&seed),
        "version": 1,
        "metadata": Value::Object(metadata),
        "components": components,
    })
}

/// Renders the CBOM, with `metadata.timestamp` only when `SOURCE_DATE_EPOCH`
/// holds Unix seconds.
pub fn render(report: &Report) -> Result<String, OutputError> {
    let ts = std::env::var(SOURCE_DATE_EPOCH)
        .ok()
        .and_then(|v| v.trim().parse::<i64>().ok());
    render_at(report, ts)
}

/// [`render`] with an explicit timestamp, for tests.
pub fn render_at(report: &Report, timestamp_secs: Option<i64>) -> Result<String, OutputError> {
    let mut s = serde_json::to_string_pretty(&document(report, timestamp_secs))?;
    s.push('\n');
    Ok(s)
}
