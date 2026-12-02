//! Cryptographic assets found in certificate and key files (Requirement 29.12).
//!
//! They are the input of `--format cbom`. A Report lists them in
//! `crypto_assets`, which is additive to schema version 1.0: the list is
//! omitted when empty. An asset never carries a subject, issuer, serial
//! number or any private key field.
use schemars::JsonSchema;
use serde::{Deserialize, Serialize};

use crate::location::RelPath;

/// Tag prefix of a source-code inventory Finding naming its algorithm, such
/// as `algorithm:RSA`. The CBOM writer reads it.
pub const ALGORITHM_TAG_PREFIX: &str = "algorithm:";
/// Tag prefix carrying the key size in bits, such as `key-bits:3072`.
pub const KEY_BITS_TAG_PREFIX: &str = "key-bits:";
/// Tag prefix carrying a parameter set that is not a bit size, such as
/// `parameter-set:1024` for ML-KEM or `parameter-set:SHA2-128s` for SLH-DSA.
pub const PARAMETER_SET_TAG_PREFIX: &str = "parameter-set:";

/// What a certificate or key file held.
#[derive(
    Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize, JsonSchema,
)]
#[serde(rename_all = "snake_case")]
pub enum CryptoAssetKind {
    Certificate,
    PublicKey,
    PrivateKey,
}

/// File encoding of the asset.
#[derive(
    Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize, JsonSchema,
)]
#[serde(rename_all = "snake_case")]
pub enum CryptoFormat {
    Pem,
    Der,
}

/// Where an asset was seen.
#[derive(
    Debug, Clone, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize, JsonSchema,
)]
pub struct CryptoOccurrence {
    pub file: RelPath,
    /// 1-based line of the PEM `BEGIN` line, 1 for DER.
    pub line: u32,
}

/// One certificate or key, merged over every place it occurs.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct CryptoAsset {
    pub kind: CryptoAssetKind,
    pub format: CryptoFormat,
    /// Public-key algorithm name, such as `RSA`, `EC` or `Ed25519`.
    pub algorithm: String,
    /// Dotted OID of the public-key algorithm.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub oid: Option<String>,
    /// RSA modulus length in bits, when known.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub key_bits: Option<u32>,
    /// Elliptic curve name, when known.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub curve: Option<String>,
    /// Parameter set of a post-quantum key, such as `1024` (ML-KEM-1024),
    /// `87` (ML-DSA-87) or `SHA2-128s` (SLH-DSA).
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub parameter_set: Option<String>,
    /// Certificate signature algorithm, such as `sha256WithRSAEncryption`.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub signature_algorithm: Option<String>,
    /// Dotted OID of the signature algorithm.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub signature_oid: Option<String>,
    /// Certificate `notAfter` as `YYYY-MM-DDTHH:MM:SSZ`.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub not_after: Option<String>,
    /// SHA-256 (hex) of the DER `SubjectPublicKeyInfo`. Absent for private
    /// keys, whose public part is never rebuilt.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub key_digest: Option<String>,
    /// True when a quantum computer running Shor's algorithm breaks the key.
    pub quantum_vulnerable: bool,
    /// Sorted, distinct.
    pub occurrences: Vec<CryptoOccurrence>,
}

impl CryptoAsset {
    /// Identity of an asset: two assets with the same key are one asset with
    /// several occurrences. A private key has no digest, so its first
    /// occurrence is part of its identity and two private keys never merge.
    pub fn identity(&self) -> String {
        let first = self
            .occurrences
            .first()
            .map(|o| format!("{}:{}", o.file.as_str(), o.line))
            .unwrap_or_default();
        format!(
            "{:?}|{}|{}|{}|{}|{}|{}|{}|{}|{}",
            self.kind,
            self.algorithm,
            self.key_bits.map(|b| b.to_string()).unwrap_or_default(),
            self.curve.as_deref().unwrap_or(""),
            self.parameter_set.as_deref().unwrap_or(""),
            self.signature_oid.as_deref().unwrap_or(""),
            self.not_after.as_deref().unwrap_or(""),
            self.key_digest.as_deref().unwrap_or(""),
            self.oid.as_deref().unwrap_or(""),
            if self.key_digest.is_some() {
                ""
            } else {
                &first
            },
        )
    }
}

/// Merges assets with the same identity and sorts the result, so the list
/// does not depend on discovery order.
pub fn merge_crypto_assets(assets: Vec<CryptoAsset>) -> Vec<CryptoAsset> {
    let mut by_id: std::collections::BTreeMap<String, CryptoAsset> =
        std::collections::BTreeMap::new();
    for a in assets {
        match by_id.entry(a.identity()) {
            std::collections::btree_map::Entry::Vacant(v) => {
                v.insert(a);
            }
            std::collections::btree_map::Entry::Occupied(mut o) => {
                o.get_mut().occurrences.extend(a.occurrences);
            }
        }
    }
    by_id
        .into_values()
        .map(|mut a| {
            a.occurrences.sort();
            a.occurrences.dedup();
            a
        })
        .collect()
}

/// What is known about a cryptographic algorithm: the single table behind
/// the inventory evidence, the quantum-vulnerable flag and the CBOM
/// `algorithmProperties`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct AlgorithmInfo {
    /// Canonical name used in evidence.
    pub name: &'static str,
    /// Broken by a quantum computer (Shor's algorithm).
    pub quantum_vulnerable: bool,
    /// A post-quantum algorithm standardized by NIST (FIPS 203, 204, 205,
    /// SP 800-208).
    pub post_quantum: bool,
    /// CycloneDX 1.6 `algorithmProperties.primitive` value.
    pub primitive: &'static str,
    /// Dotted OID of the algorithm, when it has one.
    pub oid: Option<&'static str>,
    /// CycloneDX 1.6 `cryptoFunctions` values.
    pub functions: &'static [&'static str],
    /// Public standard that defines the algorithm and, for a
    /// quantum-vulnerable row, the migration guidance.
    pub standard: &'static str,
}

// ---- the quantum-vulnerable table: public-standard citations ----
//
// Every public-key algorithm below rests on integer factoring, the discrete
// logarithm or the elliptic-curve discrete logarithm. Shor's algorithm
// (P. W. Shor, "Polynomial-Time Algorithms for Prime Factorization and
// Discrete Logarithms on a Quantum Computer", SIAM J. Comput. 26(5), 1997)
// solves all three in polynomial time on a large fault-tolerant quantum
// computer. NIST IR 8547 (initial public draft, Nov. 2024), "Transition to
// Post-Quantum Cryptography Standards", deprecates these algorithms at
// 112-bit security after 2030 and disallows them after 2035. The standardized
// replacements are FIPS 203 (ML-KEM, key establishment), FIPS 204 (ML-DSA)
// and FIPS 205 (SLH-DSA), both signatures. Per-row sources:
//
// * RSA: PKCS #1 v2.2, RFC 8017; OID rsaEncryption from RFC 8017 appendix A.1.
// * DSA: FIPS 186-5 (generation withdrawn, verification of old signatures
//   only); OID id-dsa from RFC 3279 section 2.3.2.
// * ECDSA / EC keys: FIPS 186-5 and ANSI X9.62; OID id-ecPublicKey from
//   RFC 5480 section 2.1.1. The same key type is used for ECDH.
// * ECDH: NIST SP 800-56A Rev. 3 (pair-wise key establishment).
// * DH: NIST SP 800-56A Rev. 3, RFC 7919 (named finite-field groups) and
//   PKCS #3; OIDs dhKeyAgreement (PKCS #3) and dhpublicnumber (RFC 3279).
// * Ed25519, Ed448: RFC 8032 and FIPS 186-5; OIDs from RFC 8410.
// * X25519, X448: RFC 7748; OIDs from RFC 8410.
//
// The source-code inventory (Requirement 29.6) covers RSA, DSA, ECDSA, ECDH and
// Diffie-Hellman. The EC, Ed25519, Ed448, X25519 and X448 rows are reached
// from certificate and key files.
const STD_RSA: &str = "RFC 8017; NIST IR 8547 (replace with FIPS 203/204/205)";
const STD_DSA: &str = "FIPS 186-5; NIST IR 8547 (replace with FIPS 204/205)";
const STD_EC: &str =
    "FIPS 186-5, ANSI X9.62, RFC 5480; NIST IR 8547 (replace with FIPS 203/204/205)";
const STD_ECDH: &str = "NIST SP 800-56A Rev. 3; NIST IR 8547 (replace with FIPS 203)";
const STD_DH: &str = "NIST SP 800-56A Rev. 3, RFC 7919; NIST IR 8547 (replace with FIPS 203)";
const STD_EDDSA: &str = "RFC 8032, RFC 8410, FIPS 186-5; NIST IR 8547 (replace with FIPS 204/205)";
const STD_XDH: &str = "RFC 7748, RFC 8410; NIST IR 8547 (replace with FIPS 203)";

const fn qv(
    name: &'static str,
    primitive: &'static str,
    oid: Option<&'static str>,
    functions: &'static [&'static str],
    standard: &'static str,
) -> AlgorithmInfo {
    AlgorithmInfo {
        name,
        quantum_vulnerable: true,
        post_quantum: false,
        primitive,
        oid,
        functions,
        standard,
    }
}

const fn classical(
    name: &'static str,
    primitive: &'static str,
    standard: &'static str,
) -> AlgorithmInfo {
    AlgorithmInfo {
        name,
        quantum_vulnerable: false,
        post_quantum: false,
        primitive,
        oid: None,
        functions: &[],
        standard,
    }
}
const fn pq(
    name: &'static str,
    primitive: &'static str,
    functions: &'static [&'static str],
    standard: &'static str,
) -> AlgorithmInfo {
    AlgorithmInfo {
        name,
        quantum_vulnerable: false,
        post_quantum: true,
        primitive,
        oid: None,
        functions,
        standard,
    }
}

/// The algorithm table. Sorted by nothing in particular: look up by name.
pub const CRYPTO_ALGORITHMS: &[AlgorithmInfo] = &[
    qv("ECDH", "key-agree", None, &["keyderive"], STD_ECDH),
    qv("ECDSA", "signature", None, &["sign", "verify"], STD_EC),
    qv(
        "RSA",
        "pke",
        Some("1.2.840.113549.1.1.1"),
        &["encrypt", "decrypt", "sign", "verify"],
        STD_RSA,
    ),
    qv(
        "DSA",
        "signature",
        Some("1.2.840.10040.4.1"),
        &["sign", "verify"],
        STD_DSA,
    ),
    qv(
        "DH",
        "key-agree",
        Some("1.2.840.113549.1.3.1"),
        &["keyderive"],
        STD_DH,
    ),
    // `id-ecPublicKey` serves ECDSA and ECDH alike, so the primitive is not
    // pinned.
    qv(
        "EC",
        "unknown",
        Some("1.2.840.10045.2.1"),
        &["sign", "verify", "keyderive"],
        STD_EC,
    ),
    qv(
        "Ed25519",
        "signature",
        Some("1.3.101.112"),
        &["sign", "verify"],
        STD_EDDSA,
    ),
    qv(
        "Ed448",
        "signature",
        Some("1.3.101.113"),
        &["sign", "verify"],
        STD_EDDSA,
    ),
    qv(
        "X25519",
        "key-agree",
        Some("1.3.101.110"),
        &["keyderive"],
        STD_XDH,
    ),
    qv(
        "X448",
        "key-agree",
        Some("1.3.101.111"),
        &["keyderive"],
        STD_XDH,
    ),
    // Post-quantum algorithms. The OID depends on the parameter set, so a row
    // has none; a certificate or key carries its own.
    pq(
        "ML-KEM",
        "kem",
        &["keygen", "encapsulate", "decapsulate"],
        "FIPS 203 (ML-KEM-512, -768, -1024)",
    ),
    pq(
        "ML-DSA",
        "signature",
        &["keygen", "sign", "verify"],
        "FIPS 204 (ML-DSA-44, -65, -87)",
    ),
    pq(
        "SLH-DSA",
        "signature",
        &["keygen", "sign", "verify"],
        "FIPS 205 (SLH-DSA, SHA2 and SHAKE parameter sets)",
    ),
    pq(
        "LMS",
        "signature",
        &["sign", "verify"],
        "NIST SP 800-208, RFC 8554 (stateful hash-based signatures)",
    ),
    pq(
        "XMSS",
        "signature",
        &["sign", "verify"],
        "NIST SP 800-208, RFC 8391 (stateful hash-based signatures)",
    ),
    classical("MD5", "hash", "RFC 1321; broken, RFC 6151"),
    classical(
        "SHA-1",
        "hash",
        "FIPS 180-4; collisions, NIST SP 800-131A Rev. 2",
    ),
    classical(
        "DES",
        "block-cipher",
        "FIPS 46-3 (withdrawn); NIST SP 800-131A Rev. 2",
    ),
    classical("RC4", "stream-cipher", "RFC 7465 (prohibits RC4 in TLS)"),
];

/// The table row of a canonical algorithm name.
pub fn algorithm_info(name: &str) -> Option<&'static AlgorithmInfo> {
    CRYPTO_ALGORITHMS.iter().find(|a| a.name == name)
}

/// Where an algorithm stands against the NSA Commercial National Security
/// Algorithm Suite 2.0 (CNSA 2.0), "Commercial National Security Algorithm
/// Suite 2.0 Cybersecurity Advisory" (NSA, Sept. 2022, updated with the FAQ
/// of 2024 and 2025). The suite lists ML-KEM-1024 for key establishment,
/// ML-DSA-87 for signatures and LMS or XMSS (NIST SP 800-208) for software and
/// firmware signing. Traditional public-key algorithms are not in it. The
/// transition runs from 2025 to 2033 by use case: software and firmware
/// signing prefers CNSA 2.0 from 2025 and uses it exclusively by 2030, web
/// browsers, servers and cloud services and operating systems by 2033.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Cnsa2Status {
    /// Named by CNSA 2.0 (ML-KEM-1024, ML-DSA-87, LMS, XMSS).
    Approved,
    /// A quantum-vulnerable public-key algorithm: not in the suite, to be
    /// replaced.
    Replace,
    /// A post-quantum algorithm or parameter set that CNSA 2.0 does not name
    /// (ML-KEM-512 and -768, ML-DSA-44 and -65, SLH-DSA).
    NotApproved,
}
impl Cnsa2Status {
    /// Value of the `bellu-scan:cnsa-2.0` CBOM property.
    pub fn as_str(self) -> &'static str {
        match self {
            Cnsa2Status::Approved => "approved",
            Cnsa2Status::Replace => "replace",
            Cnsa2Status::NotApproved => "not-approved",
        }
    }
}
/// CNSA 2.0 status of an algorithm, with its parameter set when it has one
/// (`1024` for ML-KEM, `87` for ML-DSA). `None` when the algorithm is outside
/// the public-key question (hashes, symmetric ciphers) or the parameter set
/// is needed and unknown: nothing is claimed then.
pub fn cnsa2_status(name: &str, parameter_set: Option<&str>) -> Option<Cnsa2Status> {
    let info = algorithm_info(name)?;
    if info.quantum_vulnerable {
        return Some(Cnsa2Status::Replace);
    }
    let named = |wanted: &str| {
        parameter_set.map(|p| {
            if p == wanted {
                Cnsa2Status::Approved
            } else {
                Cnsa2Status::NotApproved
            }
        })
    };
    match name {
        "ML-KEM" => named("1024"),
        "ML-DSA" => named("87"),
        "LMS" | "XMSS" => Some(Cnsa2Status::Approved),
        "SLH-DSA" => Some(Cnsa2Status::NotApproved),
        _ => None,
    }
}
/// NIST security category (1 to 5) of a post-quantum parameter set, or 0 for a
/// quantum-vulnerable algorithm, which is CycloneDX `nistQuantumSecurityLevel`.
/// Sources: FIPS 203 Table 2, FIPS 204 Table 1, FIPS 205 Table 2.
pub fn nist_quantum_level(name: &str, parameter_set: Option<&str>) -> Option<u8> {
    let info = algorithm_info(name)?;
    if info.quantum_vulnerable {
        return Some(0);
    }
    let p = parameter_set?;
    match (name, p) {
        ("ML-KEM", "512") => Some(1),
        ("ML-KEM", "768") => Some(3),
        ("ML-KEM", "1024") => Some(5),
        ("ML-DSA", "44") => Some(2),
        ("ML-DSA", "65") => Some(3),
        ("ML-DSA", "87") => Some(5),
        ("SLH-DSA", p) if p.contains("128") => Some(1),
        ("SLH-DSA", p) if p.contains("192") => Some(3),
        ("SLH-DSA", p) if p.contains("256") => Some(5),
        _ => None,
    }
}
/// The CNSA 2.0 replacement a quantum-vulnerable algorithm points to, from its
/// CycloneDX primitive: key establishment moves to ML-KEM-1024, signatures to
/// ML-DSA-87 (LMS or XMSS for software and firmware signing).
pub fn cnsa2_guidance(name: &str) -> Option<&'static str> {
    let info = algorithm_info(name).filter(|i| i.quantum_vulnerable)?;
    Some(match info.primitive {
        "signature" => {
            "CNSA 2.0 replaces it with ML-DSA-87 (LMS or XMSS for software and firmware signing)"
        }
        "key-agree" | "kem" => "CNSA 2.0 replaces it with ML-KEM-1024",
        _ => {
            "CNSA 2.0 replaces it with ML-KEM-1024 for key establishment and ML-DSA-87 for signatures"
        }
    })
}
