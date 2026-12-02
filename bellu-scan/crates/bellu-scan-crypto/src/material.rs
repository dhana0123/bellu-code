//! Certificate and key files: PEM and DER parsing, then the time-independent
//! facts the checks need (design: Crypto_Engine, "Certificates and keys").
//!
//! A small reader for the ASN.1 DER subset X.509 uses, written for this crate
//! (the sandbox has no network for new dependencies; see the decision log).
//! Rules for every function here:
//! * parsing never panics and never allocates from an untrusted length;
//! * only lengths and algorithm identifiers of private keys are read. No
//!   private field is copied, stored or printed (Req 29, design);
//! * an OID that is not in the tables is skipped, never guessed.
use bellu_scan_finding::{CryptoFormat, sha256_hex};
/// What a file held.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Parsed {
    /// One or more assets (certificate, public or private key).
    Assets(Vec<Asset>),
    /// Encrypted keys, keystores, requests, other PEM tags, SSH public keys
    /// or an empty file: nothing to report and no warning.
    Skipped,
    /// A candidate that yields nothing and is not a known skip: the caller
    /// adds the `crypto_parse_failed` warning (Req 29.11).
    Failed,
}
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AssetKind {
    Certificate,
    PublicKey,
    PrivateKey,
}
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum KeyAlg {
    Rsa,
    Ec,
    Dsa,
    Ed25519,
    Ed448,
    X25519,
    X448,
    Dh,
    MlKem,
    MlDsa,
    SlhDsa,
}
impl KeyAlg {
    pub fn name(self) -> &'static str {
        match self {
            KeyAlg::Rsa => "RSA",
            KeyAlg::Ec => "EC",
            KeyAlg::Dsa => "DSA",
            KeyAlg::Ed25519 => "Ed25519",
            KeyAlg::Ed448 => "Ed448",
            KeyAlg::X25519 => "X25519",
            KeyAlg::X448 => "X448",
            KeyAlg::Dh => "DH",
            KeyAlg::MlKem => "ML-KEM",
            KeyAlg::MlDsa => "ML-DSA",
            KeyAlg::SlhDsa => "SLH-DSA",
        }
    }
    /// A NIST post-quantum algorithm (FIPS 203, 204, 205).
    pub fn is_post_quantum(self) -> bool {
        matches!(self, KeyAlg::MlKem | KeyAlg::MlDsa | KeyAlg::SlhDsa)
    }
}
/// How a certificate is signed, as far as the checks care.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SigHash {
    Md5,
    Sha1,
}
impl SigHash {
    pub fn name(self) -> &'static str {
        match self {
            SigHash::Md5 => "MD5",
            SigHash::Sha1 => "SHA-1",
        }
    }
}
/// What was read from one certificate or key.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Asset {
    pub kind: AssetKind,
    /// 1-based line of the PEM `BEGIN` line, 1 for DER.
    pub line: u32,
    pub alg: KeyAlg,
    /// RSA modulus length, or DSA and DH prime length, in bits; `None` when
    /// unknown.
    pub bits: Option<u32>,
    pub curve: Option<&'static str>,
    /// Set for certificates whose signature hash is MD5 or SHA-1.
    pub weak_sig: Option<(SigHash, &'static str)>,
    /// `notAfter` as Unix seconds; `None` when missing or unreadable.
    pub not_after: Option<i64>,
    pub format: CryptoFormat,
    /// Dotted OID of the public-key algorithm.
    pub oid: Option<String>,
    /// SHA-256 (hex) of the `SubjectPublicKeyInfo`; `None` for private keys.
    pub key_digest: Option<String>,
    /// Signature algorithm of a certificate: dotted OID and, when the table
    /// knows it, the name.
    pub signature: Option<(String, Option<&'static str>)>,
}
// ---- DER reader ----
struct Tlv<'a> {
    tag: u8,
    content: &'a [u8],
}
/// Reads one definite-length element and returns it with the rest.
fn read(buf: &[u8]) -> Option<(Tlv<'_>, &[u8])> {
    let (&tag, rest) = buf.split_first()?;
    if tag & 0x1f == 0x1f {
        return None; // high tag numbers are not used here
    }
    let (&l0, rest) = rest.split_first()?;
    let (len, rest) = if l0 < 0x80 {
        (usize::from(l0), rest)
    } else {
        let n = usize::from(l0 & 0x7f);
        if n == 0 || n > 4 || rest.len() < n {
            return None; // indefinite or absurd length
        }
        let len = rest[..n]
            .iter()
            .fold(0usize, |acc, b| (acc << 8) | usize::from(*b));
        (len, &rest[n..])
    };
    if rest.len() < len {
        return None;
    }
    Some((
        Tlv {
            tag,
            content: &rest[..len],
        },
        &rest[len..],
    ))
}
fn expect(buf: &[u8], tag: u8) -> Option<(&[u8], &[u8])> {
    let (t, rest) = read(buf)?;
    (t.tag == tag).then_some((t.content, rest))
}
const SEQ: u8 = 0x30;
const INT: u8 = 0x02;
const OID: u8 = 0x06;
const BITS: u8 = 0x03;
const OCTETS: u8 = 0x04;
fn oid_string(b: &[u8]) -> Option<String> {
    if b.is_empty() || b.len() > 24 {
        return None;
    }
    let mut arcs: Vec<u64> = Vec::new();
    let mut cur: u64 = 0;
    for (i, byte) in b.iter().enumerate() {
        cur = cur.checked_mul(128)?.checked_add(u64::from(byte & 0x7f))?;
        if byte & 0x80 == 0 {
            if arcs.is_empty() {
                let first = (cur / 40).min(2);
                arcs.push(first);
                arcs.push(cur - first * 40);
            } else {
                arcs.push(cur);
            }
            cur = 0;
        } else if i + 1 == b.len() {
            return None;
        }
    }
    Some(
        arcs.iter()
            .map(u64::to_string)
            .collect::<Vec<_>>()
            .join("."),
    )
}
/// Bit length of a positive INTEGER content, `None` for zero or empty.
fn int_bits(content: &[u8]) -> Option<u32> {
    let start = content.iter().position(|b| *b != 0)?;
    let rest = &content[start..];
    let bits = (rest.len() - 1) * 8 + (8 - rest[0].leading_zeros() as usize);
    u32::try_from(bits).ok()
}
// ---- OID tables ----
fn key_alg_of(oid: &str) -> Option<KeyAlg> {
    Some(match oid {
        "1.2.840.113549.1.1.1" | "1.2.840.113549.1.1.10" | "1.2.840.113549.1.1.7" => KeyAlg::Rsa,
        "1.2.840.10045.2.1" => KeyAlg::Ec,
        "1.2.840.10040.4.1" => KeyAlg::Dsa,
        "1.3.101.112" => KeyAlg::Ed25519,
        "1.3.101.113" => KeyAlg::Ed448,
        "1.3.101.110" => KeyAlg::X25519,
        "1.3.101.111" => KeyAlg::X448,
        "1.2.840.113549.1.3.1" | "1.2.840.10046.2.1" => KeyAlg::Dh,
        _ => return pq_of(oid).map(|(a, _)| a),
    })
}
/// NIST post-quantum object identifiers (NIST CSOR registry, arcs
/// 2.16.840.1.101.3.4.3 for signatures and .4.4 for KEMs; used by RFC 9881
/// for ML-DSA, RFC 9909 for SLH-DSA, RFC 9935 for ML-KEM): the algorithm and
/// its parameter set. The OID names the parameter set, so no other field is
/// read for these keys.
pub fn pq_of(oid: &str) -> Option<(KeyAlg, &'static str)> {
    Some(match oid {
        "2.16.840.1.101.3.4.4.1" => (KeyAlg::MlKem, "512"),
        "2.16.840.1.101.3.4.4.2" => (KeyAlg::MlKem, "768"),
        "2.16.840.1.101.3.4.4.3" => (KeyAlg::MlKem, "1024"),
        "2.16.840.1.101.3.4.3.17" => (KeyAlg::MlDsa, "44"),
        "2.16.840.1.101.3.4.3.18" => (KeyAlg::MlDsa, "65"),
        "2.16.840.1.101.3.4.3.19" => (KeyAlg::MlDsa, "87"),
        "2.16.840.1.101.3.4.3.20" => (KeyAlg::SlhDsa, "SHA2-128s"),
        "2.16.840.1.101.3.4.3.21" => (KeyAlg::SlhDsa, "SHA2-128f"),
        "2.16.840.1.101.3.4.3.22" => (KeyAlg::SlhDsa, "SHA2-192s"),
        "2.16.840.1.101.3.4.3.23" => (KeyAlg::SlhDsa, "SHA2-192f"),
        "2.16.840.1.101.3.4.3.24" => (KeyAlg::SlhDsa, "SHA2-256s"),
        "2.16.840.1.101.3.4.3.25" => (KeyAlg::SlhDsa, "SHA2-256f"),
        "2.16.840.1.101.3.4.3.26" => (KeyAlg::SlhDsa, "SHAKE-128s"),
        "2.16.840.1.101.3.4.3.27" => (KeyAlg::SlhDsa, "SHAKE-128f"),
        "2.16.840.1.101.3.4.3.28" => (KeyAlg::SlhDsa, "SHAKE-192s"),
        "2.16.840.1.101.3.4.3.29" => (KeyAlg::SlhDsa, "SHAKE-192f"),
        "2.16.840.1.101.3.4.3.30" => (KeyAlg::SlhDsa, "SHAKE-256s"),
        "2.16.840.1.101.3.4.3.31" => (KeyAlg::SlhDsa, "SHAKE-256f"),
        _ => return None,
    })
}
/// A named elliptic curve and its field size in bits.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Curve {
    pub name: &'static str,
    pub oid: &'static str,
    pub field_bits: u32,
}
const fn curve(name: &'static str, oid: &'static str, field_bits: u32) -> Curve {
    Curve {
        name,
        oid,
        field_bits,
    }
}
/// Named curves. Sources: SEC 2 v2 (Certicom, 2010) for the `secp*` OIDs
/// under 1.3.132.0, ANSI X9.62 for the `prime*` OIDs under 1.2.840.10045.3.1
/// and RFC 5639 for the Brainpool OIDs under 1.3.36.3.3.2.8.1.1. A curve of
/// `field_bits` bits gives about `field_bits / 2` bits of classical security.
pub const CURVES: &[Curve] = &[
    curve("secp112r1", "1.3.132.0.6", 112),
    curve("secp112r2", "1.3.132.0.7", 112),
    curve("secp128r1", "1.3.132.0.28", 128),
    curve("secp128r2", "1.3.132.0.29", 128),
    curve("secp160k1", "1.3.132.0.9", 160),
    curve("secp160r1", "1.3.132.0.8", 160),
    curve("secp160r2", "1.3.132.0.30", 160),
    curve("secp192k1", "1.3.132.0.31", 192),
    curve("P-192", "1.2.840.10045.3.1.1", 192),
    curve("secp224k1", "1.3.132.0.32", 224),
    curve("P-224", "1.3.132.0.33", 224),
    curve("secp256k1", "1.3.132.0.10", 256),
    curve("P-256", "1.2.840.10045.3.1.7", 256),
    curve("P-384", "1.3.132.0.34", 384),
    curve("P-521", "1.3.132.0.35", 521),
    curve("brainpoolP160r1", "1.3.36.3.3.2.8.1.1.1", 160),
    curve("brainpoolP192r1", "1.3.36.3.3.2.8.1.1.3", 192),
    curve("brainpoolP224r1", "1.3.36.3.3.2.8.1.1.5", 224),
    curve("brainpoolP256r1", "1.3.36.3.3.2.8.1.1.7", 256),
    curve("brainpoolP320r1", "1.3.36.3.3.2.8.1.1.9", 320),
    curve("brainpoolP384r1", "1.3.36.3.3.2.8.1.1.11", 384),
    curve("brainpoolP512r1", "1.3.36.3.3.2.8.1.1.13", 512),
];
/// Curves with fewer field bits than this have less than 112 bits of
/// classical security, the minimum NIST SP 800-57 Part 1 Rev. 5 (Table 2)
/// allows for protecting data after 2030.
pub const MIN_CURVE_FIELD_BITS: u32 = 224;
fn curve_of(oid: &str) -> Option<&'static str> {
    CURVES.iter().find(|c| c.oid == oid).map(|c| c.name)
}
/// The curve table row of a curve name.
pub fn curve_info(name: &str) -> Option<&'static Curve> {
    CURVES.iter().find(|c| c.name == name)
}
/// Signature algorithm names. Sources: RFC 8017 appendix C (PKCS#1 arcs),
/// RFC 5758 (ECDSA and DSA with SHA-2), RFC 8410 (EdDSA), X9.62 and the
/// OIW arcs for the SHA-1 and MD5 forms.
fn signature_name(oid: &str) -> Option<&'static str> {
    Some(match oid {
        "1.2.840.113549.1.1.4" | "1.3.14.3.2.3" => "md5WithRSAEncryption",
        "1.2.840.113549.1.1.5" | "1.3.14.3.2.29" => "sha1WithRSAEncryption",
        "1.2.840.113549.1.1.10" => "RSASSA-PSS",
        "1.2.840.113549.1.1.11" => "sha256WithRSAEncryption",
        "1.2.840.113549.1.1.12" => "sha384WithRSAEncryption",
        "1.2.840.113549.1.1.13" => "sha512WithRSAEncryption",
        "1.2.840.113549.1.1.14" => "sha224WithRSAEncryption",
        "1.2.840.10040.4.3" => "dsaWithSHA1",
        "2.16.840.1.101.3.4.3.2" => "dsaWithSHA256",
        "1.2.840.10045.4.1" => "ecdsaWithSHA1",
        "1.2.840.10045.4.3.1" => "ecdsaWithSHA224",
        "1.2.840.10045.4.3.2" => "ecdsaWithSHA256",
        "1.2.840.10045.4.3.3" => "ecdsaWithSHA384",
        "1.2.840.10045.4.3.4" => "ecdsaWithSHA512",
        "1.3.101.112" => "Ed25519",
        "1.3.101.113" => "Ed448",
        o => return pq_signature_name(o),
    })
}
/// Signature names for the ML-DSA and SLH-DSA OIDs.
fn pq_signature_name(oid: &str) -> Option<&'static str> {
    Some(match oid {
        "2.16.840.1.101.3.4.3.17" => "ML-DSA-44",
        "2.16.840.1.101.3.4.3.18" => "ML-DSA-65",
        "2.16.840.1.101.3.4.3.19" => "ML-DSA-87",
        "2.16.840.1.101.3.4.3.20" => "SLH-DSA-SHA2-128s",
        "2.16.840.1.101.3.4.3.21" => "SLH-DSA-SHA2-128f",
        "2.16.840.1.101.3.4.3.22" => "SLH-DSA-SHA2-192s",
        "2.16.840.1.101.3.4.3.23" => "SLH-DSA-SHA2-192f",
        "2.16.840.1.101.3.4.3.24" => "SLH-DSA-SHA2-256s",
        "2.16.840.1.101.3.4.3.25" => "SLH-DSA-SHA2-256f",
        "2.16.840.1.101.3.4.3.26" => "SLH-DSA-SHAKE-128s",
        "2.16.840.1.101.3.4.3.27" => "SLH-DSA-SHAKE-128f",
        "2.16.840.1.101.3.4.3.28" => "SLH-DSA-SHAKE-192s",
        "2.16.840.1.101.3.4.3.29" => "SLH-DSA-SHAKE-192f",
        "2.16.840.1.101.3.4.3.30" => "SLH-DSA-SHAKE-256s",
        "2.16.840.1.101.3.4.3.31" => "SLH-DSA-SHAKE-256f",
        _ => return None,
    })
}
/// MD5 and SHA-1 signature algorithms (design: both RSA arcs, DSA, ECDSA).
fn weak_sig_of(oid: &str) -> Option<(SigHash, &'static str)> {
    Some(match oid {
        "1.2.840.113549.1.1.4" | "1.3.14.3.2.3" => (SigHash::Md5, "md5WithRSAEncryption"),
        "1.2.840.113549.1.1.5" | "1.3.14.3.2.29" => (SigHash::Sha1, "sha1WithRSAEncryption"),
        "1.2.840.10040.4.3" => (SigHash::Sha1, "dsaWithSHA1"),
        "1.2.840.10045.4.1" => (SigHash::Sha1, "ecdsaWithSHA1"),
        _ => return None,
    })
}
// ---- structures ----
struct KeyInfo {
    alg: KeyAlg,
    bits: Option<u32>,
    curve: Option<&'static str>,
    oid: String,
    digest: Option<String>,
}
/// `AlgorithmIdentifier` content: the OID and, for EC, the curve OID.
fn algorithm_id(content: &[u8]) -> Option<(String, Option<&'static str>)> {
    let (oid, rest) = expect(content, OID)?;
    let oid = oid_string(oid)?;
    let curve = read(rest)
        .filter(|(t, _)| t.tag == OID)
        .and_then(|(t, _)| oid_string(t.content))
        .and_then(|c| curve_of(&c));
    Some((oid, curve))
}
/// Prime length of a DSA or DH `AlgorithmIdentifier`: the first INTEGER of
/// the parameter SEQUENCE. Public domain parameters, not key material.
fn param_prime_bits(content: &[u8]) -> Option<u32> {
    let (_, rest) = expect(content, OID)?;
    let (params, _) = expect(rest, SEQ)?;
    let (p, _) = expect(params, INT)?;
    int_bits(p)
}
/// Modulus bits of a PKCS#1 `RSAPublicKey` or `RSAPrivateKey` body. Reads the
/// first two INTEGERs only: the private form puts the version first.
fn rsa_modulus_bits(der: &[u8], private: bool) -> Option<u32> {
    let (body, _) = expect(der, SEQ)?;
    let rest = if private { expect(body, INT)?.1 } else { body };
    let (n, _) = expect(rest, INT)?;
    int_bits(n)
}
fn parse_spki(der: &[u8]) -> Option<KeyInfo> {
    let used = der.len() - read(der)?.1.len();
    let (body, _) = expect(der, SEQ)?;
    let (alg, rest) = expect(body, SEQ)?;
    let (bitstring, _) = expect(rest, BITS)?;
    let (oid, curve) = algorithm_id(alg)?;
    let kind = key_alg_of(&oid)?;
    let bits = match kind {
        KeyAlg::Rsa => bitstring
            .split_first()
            .and_then(|(_, key)| rsa_modulus_bits(key, false)),
        KeyAlg::Dsa | KeyAlg::Dh => param_prime_bits(alg),
        _ => None,
    };
    Some(KeyInfo {
        alg: kind,
        bits,
        curve,
        oid,
        digest: Some(sha256_hex(&der[..used])),
    })
}
fn parse_pkcs8(der: &[u8]) -> Option<KeyInfo> {
    let (body, _) = expect(der, SEQ)?;
    let (_, rest) = expect(body, INT)?;
    let (alg, rest) = expect(rest, SEQ)?;
    let (key, _) = expect(rest, OCTETS)?;
    let (oid, curve) = algorithm_id(alg)?;
    let kind = key_alg_of(&oid)?;
    let bits = match kind {
        KeyAlg::Rsa => rsa_modulus_bits(key, true),
        KeyAlg::Dsa | KeyAlg::Dh => param_prime_bits(alg),
        _ => None,
    };
    Some(KeyInfo {
        alg: kind,
        bits,
        curve,
        oid,
        digest: None,
    })
}
/// SEC1 `ECPrivateKey`: the private scalar is skipped, only the optional
/// curve parameter is read.
fn parse_sec1(der: &[u8]) -> Option<KeyInfo> {
    let (body, _) = expect(der, SEQ)?;
    let (_, rest) = expect(body, INT)?;
    let (_, rest) = expect(rest, OCTETS)?;
    let curve = read(rest)
        .filter(|(t, _)| t.tag == 0xa0)
        .and_then(|(t, _)| expect(t.content, OID))
        .and_then(|(o, _)| oid_string(o))
        .and_then(|o| curve_of(&o));
    Some(KeyInfo {
        alg: KeyAlg::Ec,
        bits: None,
        curve,
        oid: "1.2.840.10045.2.1".to_owned(),
        digest: None,
    })
}
/// Unix seconds of a UTCTime or GeneralizedTime element.
fn parse_time(tag: u8, content: &[u8]) -> Option<i64> {
    let s = std::str::from_utf8(content).ok()?;
    let digits = s.strip_suffix('Z')?;
    if !digits.bytes().all(|b| b.is_ascii_digit()) {
        return None;
    }
    let num = |a: usize, b: usize| digits.get(a..b)?.parse::<i64>().ok();
    let (year, rest) = match (tag, digits.len()) {
        (0x17, 12) | (0x17, 10) => {
            let yy = num(0, 2)?;
            (if yy >= 50 { 1900 + yy } else { 2000 + yy }, 2)
        }
        (0x18, 14) => (num(0, 4)?, 4),
        _ => return None,
    };
    let (mo, d, h, mi) = (
        num(rest, rest + 2)?,
        num(rest + 2, rest + 4)?,
        num(rest + 4, rest + 6)?,
        num(rest + 6, rest + 8)?,
    );
    let sec = if digits.len() > rest + 8 {
        num(rest + 8, rest + 10)?
    } else {
        0
    };
    if !(1..=12).contains(&mo) || !(1..=31).contains(&d) || h > 23 || mi > 59 || sec > 60 {
        return None;
    }
    Some(days_from_civil(year, mo, d) * 86_400 + h * 3600 + mi * 60 + sec)
}
/// Days since 1970-01-01 of a proleptic Gregorian date.
pub fn days_from_civil(y: i64, m: i64, d: i64) -> i64 {
    let y = if m <= 2 { y - 1 } else { y };
    let era = y.div_euclid(400);
    let yoe = y - era * 400;
    let mp = (m + 9) % 12;
    let doy = (153 * mp + 2) / 5 + d - 1;
    let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
    era * 146_097 + doe - 719_468
}
/// `(year, month, day)` of a day count since 1970-01-01.
pub fn civil_from_days(z: i64) -> (i64, i64, i64) {
    let z = z + 719_468;
    let era = z.div_euclid(146_097);
    let doe = z - era * 146_097;
    let yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365;
    let y = yoe + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = doy - (153 * mp + 2) / 5 + 1;
    let m = if mp < 10 { mp + 3 } else { mp - 9 };
    (if m <= 2 { y + 1 } else { y }, m, d)
}
/// `YYYY-MM-DD` of Unix seconds.
pub fn date_string(secs: i64) -> String {
    let (y, m, d) = civil_from_days(secs.div_euclid(86_400));
    format!("{y:04}-{m:02}-{d:02}")
}
/// `YYYY-MM-DDTHH:MM:SSZ` of Unix seconds.
pub fn datetime_string(secs: i64) -> String {
    let rem = secs.rem_euclid(86_400);
    format!(
        "{}T{:02}:{:02}:{:02}Z",
        date_string(secs),
        rem / 3600,
        rem % 3600 / 60,
        rem % 60
    )
}
/// What a certificate yields.
struct CertFacts {
    key: KeyInfo,
    weak: Option<(SigHash, &'static str)>,
    not_after: Option<i64>,
    signature_oid: String,
}
fn parse_cert(der: &[u8]) -> Option<CertFacts> {
    let (cert, _) = expect(der, SEQ)?;
    let (tbs, rest) = expect(cert, SEQ)?;
    let (outer_sig, _) = expect(rest, SEQ)?;
    let (outer_oid, _) = algorithm_id(outer_sig)?;
    // tbsCertificate: [0] version?, serial, signature, issuer, validity, subject, spki
    let mut cur = tbs;
    if let Some((t, after)) = read(cur)
        && t.tag == 0xa0
    {
        cur = after;
    }
    let (_, cur) = expect(cur, INT)?;
    let (inner_sig, cur) = expect(cur, SEQ)?;
    let (_, cur) = expect(cur, SEQ)?; // issuer
    let (validity, cur) = expect(cur, SEQ)?;
    let (_, cur) = expect(cur, SEQ)?; // subject
    let (spki_tlv, _) = read(cur)?;
    if spki_tlv.tag != SEQ {
        return None;
    }
    // `parse_spki` wants the whole element.
    let spki_len = cur.len() - read(cur)?.1.len();
    let key = parse_spki(&cur[..spki_len])?;
    let (_, after_nb) = read(validity)?;
    let (na, _) = read(after_nb)?;
    let not_after = parse_time(na.tag, na.content);
    let inner_oid = algorithm_id(inner_sig).map(|(o, _)| o);
    let weak = weak_sig_of(&outer_oid).or_else(|| inner_oid.as_deref().and_then(weak_sig_of));
    Some(CertFacts {
        key,
        weak,
        not_after,
        signature_oid: outer_oid,
    })
}
const RSA_OID: &str = "1.2.840.113549.1.1.1";
/// DER of a definite-length element.
fn encode(tag: u8, content: &[u8]) -> Vec<u8> {
    let mut out = vec![tag];
    let len = content.len();
    if len < 0x80 {
        out.push(u8::try_from(len).unwrap_or(0));
    } else {
        let bytes: Vec<u8> = len
            .to_be_bytes()
            .into_iter()
            .skip_while(|b| *b == 0)
            .collect();
        out.push(0x80 | u8::try_from(bytes.len()).unwrap_or(0));
        out.extend(bytes);
    }
    out.extend_from_slice(content);
    out
}
/// The `SubjectPublicKeyInfo` of a PKCS#1 `RSAPublicKey`.
fn rsa_spki(pkcs1: &[u8]) -> Vec<u8> {
    // OID 1.2.840.113549.1.1.1 followed by NULL.
    let alg = encode(
        SEQ,
        &[
            0x06, 0x09, 0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x01, 0x01, 0x05, 0x00,
        ],
    );
    let mut bits = vec![0u8];
    bits.extend_from_slice(pkcs1);
    let mut body = alg;
    body.extend(encode(BITS, &bits));
    encode(SEQ, &body)
}
// ---- base64 and PEM ----
fn b64_value(b: u8) -> Option<u8> {
    Some(match b {
        b'A'..=b'Z' => b - b'A',
        b'a'..=b'z' => b - b'a' + 26,
        b'0'..=b'9' => b - b'0' + 52,
        b'+' | b'-' => 62,
        b'/' | b'_' => 63,
        _ => return None,
    })
}
/// Standard base64, whitespace ignored, padding optional.
pub fn base64_decode(text: &str) -> Option<Vec<u8>> {
    let mut out = Vec::with_capacity(text.len() / 4 * 3);
    let (mut acc, mut nbits) = (0u32, 0u32);
    for b in text.bytes().filter(|b| !b.is_ascii_whitespace()) {
        if b == b'=' {
            break;
        }
        acc = (acc << 6) | u32::from(b64_value(b)?);
        nbits += 6;
        if nbits >= 8 {
            nbits -= 8;
            out.push(u8::try_from((acc >> nbits) & 0xff).ok()?);
        }
    }
    Some(out)
}
struct PemBlock<'a> {
    tag: &'a str,
    /// 1-based line of the `BEGIN` line.
    line: u32,
    headers: Vec<&'a str>,
    body: String,
    complete: bool,
}
fn pem_blocks(text: &str) -> Vec<PemBlock<'_>> {
    let mut blocks = Vec::new();
    let mut cur: Option<PemBlock<'_>> = None;
    let mut in_headers = false;
    for (i, raw) in text.lines().enumerate() {
        let line = raw.trim();
        if let Some(tag) = line
            .strip_prefix("-----BEGIN ")
            .and_then(|r| r.strip_suffix("-----"))
        {
            // An unterminated block before this one is kept as incomplete.
            blocks.extend(cur.take());
            cur = Some(PemBlock {
                tag,
                line: u32::try_from(i + 1).unwrap_or(u32::MAX),
                headers: Vec::new(),
                body: String::new(),
                complete: false,
            });
            in_headers = true;
        } else if let Some(b) = cur.as_mut() {
            if line.starts_with("-----END ") {
                b.complete = true;
                blocks.extend(cur.take());
                in_headers = false;
            } else if in_headers && line.contains(':') {
                b.headers.push(line);
            } else if in_headers && line.is_empty() {
                in_headers = false;
            } else {
                in_headers = false;
                b.body.push_str(line);
            }
        }
    }
    blocks.extend(cur);
    blocks
}
enum One {
    Asset(Asset),
    Skip,
    Fail,
}
fn asset_from(info: KeyInfo, kind: AssetKind, line: u32, format: CryptoFormat) -> Asset {
    Asset {
        kind,
        line,
        alg: info.alg,
        bits: info.bits,
        curve: info.curve,
        weak_sig: None,
        not_after: None,
        format,
        oid: Some(info.oid),
        key_digest: info.digest,
        signature: None,
    }
}
fn from_der_cert(der: &[u8], line: u32, format: CryptoFormat) -> One {
    match parse_cert(der) {
        Some(c) => {
            let mut a = asset_from(c.key, AssetKind::Certificate, line, format);
            a.weak_sig = c.weak;
            a.not_after = c.not_after;
            a.signature = Some((c.signature_oid.clone(), signature_name(&c.signature_oid)));
            One::Asset(a)
        }
        None => One::Fail,
    }
}
fn from_info(info: Option<KeyInfo>, kind: AssetKind, line: u32) -> One {
    info.map_or(One::Fail, |i| {
        One::Asset(asset_from(i, kind, line, CryptoFormat::Pem))
    })
}
fn pem_block(b: &PemBlock<'_>) -> One {
    let encrypted_header = b
        .headers
        .iter()
        .any(|h| h.to_ascii_uppercase().contains("ENCRYPTED"));
    let known = matches!(
        b.tag,
        "CERTIFICATE"
            | "TRUSTED CERTIFICATE"
            | "X509 CERTIFICATE"
            | "PUBLIC KEY"
            | "RSA PUBLIC KEY"
            | "PRIVATE KEY"
            | "RSA PRIVATE KEY"
            | "EC PRIVATE KEY"
            | "DSA PRIVATE KEY"
    );
    // Encrypted keys and unknown tags are skipped quietly.
    if !known || encrypted_header {
        return One::Skip;
    }
    let Some(der) = base64_decode(&b.body).filter(|d| b.complete && !d.is_empty()) else {
        return One::Fail;
    };
    match b.tag {
        "CERTIFICATE" | "TRUSTED CERTIFICATE" | "X509 CERTIFICATE" => {
            from_der_cert(&der, b.line, CryptoFormat::Pem)
        }
        "PUBLIC KEY" => from_info(parse_spki(&der), AssetKind::PublicKey, b.line),
        "RSA PUBLIC KEY" => from_info(
            rsa_modulus_bits(&der, false).map(|bits| KeyInfo {
                alg: KeyAlg::Rsa,
                bits: Some(bits),
                curve: None,
                oid: RSA_OID.to_owned(),
                // The digest of the equivalent SubjectPublicKeyInfo, so the
                // same key in PKCS#1 and SPKI form is one asset.
                digest: Some(sha256_hex(&rsa_spki(&der))),
            }),
            AssetKind::PublicKey,
            b.line,
        ),
        "PRIVATE KEY" => from_info(parse_pkcs8(&der), AssetKind::PrivateKey, b.line),
        "RSA PRIVATE KEY" => from_info(
            rsa_modulus_bits(&der, true).map(|bits| KeyInfo {
                alg: KeyAlg::Rsa,
                bits: Some(bits),
                curve: None,
                oid: RSA_OID.to_owned(),
                digest: None,
            }),
            AssetKind::PrivateKey,
            b.line,
        ),
        "EC PRIVATE KEY" => from_info(parse_sec1(&der), AssetKind::PrivateKey, b.line),
        // The tag alone gives the family; the size is not read.
        "DSA PRIVATE KEY" => from_info(
            expect(&der, SEQ).map(|_| KeyInfo {
                alg: KeyAlg::Dsa,
                bits: None,
                curve: None,
                oid: "1.2.840.10040.4.1".to_owned(),
                digest: None,
            }),
            AssetKind::PrivateKey,
            b.line,
        ),
        _ => One::Skip,
    }
}
/// Parses the content of a candidate file: PEM first (several blocks, a bad
/// block does not hide a good one), then a raw DER certificate, then a DER
/// SubjectPublicKeyInfo or PKCS#8 key.
pub fn parse_material(bytes: &[u8]) -> Parsed {
    if bytes.iter().all(u8::is_ascii_whitespace) {
        return Parsed::Skipped;
    }
    if let Ok(text) = std::str::from_utf8(bytes)
        && text.contains("-----BEGIN ")
    {
        let (mut assets, mut skipped, mut failed) = (Vec::new(), false, false);
        for b in pem_blocks(text) {
            match pem_block(&b) {
                One::Asset(a) => assets.push(a),
                One::Skip => skipped = true,
                One::Fail => failed = true,
            }
        }
        return match (assets.is_empty(), failed, skipped) {
            (false, _, _) => Parsed::Assets(assets),
            (true, true, _) => Parsed::Failed,
            (true, false, _) => Parsed::Skipped,
        };
    }
    if is_ssh_public_key(bytes) {
        return Parsed::Skipped;
    }
    if let One::Asset(a) = from_der_cert(bytes, 1, CryptoFormat::Der) {
        return Parsed::Assets(vec![a]);
    }
    if let Some(i) = parse_spki(bytes) {
        return Parsed::Assets(vec![asset_from(
            i,
            AssetKind::PublicKey,
            1,
            CryptoFormat::Der,
        )]);
    }
    if let Some(i) = parse_pkcs8(bytes) {
        return Parsed::Assets(vec![asset_from(
            i,
            AssetKind::PrivateKey,
            1,
            CryptoFormat::Der,
        )]);
    }
    Parsed::Failed
}
/// `ssh-rsa AAAA...` style one-line public keys (`id_rsa.pub`).
fn is_ssh_public_key(bytes: &[u8]) -> bool {
    ["ssh-", "ecdsa-sha2-", "sk-ssh-", "sk-ecdsa-"]
        .iter()
        .any(|p| bytes.starts_with(p.as_bytes()))
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn civil_round_trip() {
        assert_eq!(days_from_civil(1970, 1, 1), 0);
        assert_eq!(civil_from_days(0), (1970, 1, 1));
        for d in [-1000, 0, 10_957, 20_000, 60_000] {
            let (y, m, dd) = civil_from_days(d);
            assert_eq!(days_from_civil(y, m, dd), d);
        }
        assert_eq!(
            date_string(days_from_civil(2020, 2, 29) * 86_400),
            "2020-02-29"
        );
    }
    #[test]
    fn times_parse_and_bad_ones_do_not() {
        assert_eq!(
            parse_time(0x17, b"200101000000Z"),
            Some(days_from_civil(2020, 1, 1) * 86_400)
        );
        assert_eq!(
            parse_time(0x17, b"500101000000Z"),
            Some(days_from_civil(1950, 1, 1) * 86_400)
        );
        assert_eq!(
            parse_time(0x18, b"20500101000000Z"),
            Some(days_from_civil(2050, 1, 1) * 86_400)
        );
        assert_eq!(parse_time(0x17, b"201301000000Z"), None);
        assert_eq!(parse_time(0x17, b"20010100000"), None);
        assert_eq!(parse_time(0x18, b"2001010100000aZ"), None);
    }
    #[test]
    fn base64_and_oid() {
        assert_eq!(base64_decode("TWFu\nTWE=").unwrap(), b"ManMa");
        assert!(base64_decode("TW*u").is_none());
        assert_eq!(
            oid_string(&[0x2a, 0x86, 0x48, 0x86, 0xf7, 0x0d, 0x01, 0x01, 0x01]).as_deref(),
            Some("1.2.840.113549.1.1.1")
        );
        assert_eq!(oid_string(&[]), None);
        assert_eq!(oid_string(&[0x2a, 0x86]), None);
    }
    #[test]
    fn modulus_bits() {
        assert_eq!(int_bits(&[0x00, 0x80]), Some(8));
        assert_eq!(int_bits(&[0x00, 0xff, 0xff]), Some(16));
        assert_eq!(int_bits(&[0x01, 0x00]), Some(9));
        assert_eq!(int_bits(&[0, 0]), None);
    }
    #[test]
    fn junk_is_failed_or_skipped_never_a_panic() {
        assert_eq!(parse_material(b""), Parsed::Skipped);
        assert_eq!(parse_material(b"  \n"), Parsed::Skipped);
        assert_eq!(
            parse_material(&[0x30, 0x84, 0xff, 0xff, 0xff, 0xff]),
            Parsed::Failed
        );
        assert_eq!(parse_material(&[0x30, 0x80, 0, 0]), Parsed::Failed);
        assert_eq!(
            parse_material(b"ssh-rsa AAAAB3 user@host\n"),
            Parsed::Skipped
        );
        assert_eq!(parse_material(b"hello world"), Parsed::Failed);
        assert_eq!(
            parse_material(b"-----BEGIN CERTIFICATE-----\n!!!\n-----END CERTIFICATE-----\n"),
            Parsed::Failed
        );
        assert_eq!(
            parse_material(
                b"-----BEGIN CERTIFICATE REQUEST-----\nAAAA\n-----END CERTIFICATE REQUEST-----\n"
            ),
            Parsed::Skipped
        );
    }
}
