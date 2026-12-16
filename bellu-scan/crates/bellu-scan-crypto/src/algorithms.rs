//! The algorithm table and the string helpers behind the source rules:
//! `alg/mode/padding` parsing, weak-name lists, same-file constant folding of
//! the algorithm argument and the inventory name of a call (design:
//! Crypto_Engine; Study_Note `crypto.md`, "Decisions").
//!
//! One table (`ALGORITHMS`) feeds the inventory evidence and the certificate
//! key names, so a name is spelled in one place.
use bellu_scan_finding::{AlgorithmInfo, algorithm_info};
use regex::Regex;
/// Role of an algorithm, for the inventory.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Family {
    Hash,
    BlockCipher,
    StreamCipher,
    PublicKey,
}
/// One row of the source-call table: how a callee is recognized. What is
/// known about the algorithm itself (primitive, OID, quantum status,
/// standard) lives in `bellu_scan_finding::CRYPTO_ALGORITHMS`, so the
/// inventory and the CBOM spell it once.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Algorithm {
    /// Canonical name used in evidence.
    pub name: &'static str,
    pub family: Family,
    /// Lower-case fragments of a callee name that identify it. The first row
    /// whose fragment occurs wins, so order matters (`ecdh` before `ec`).
    callee_fragments: &'static [&'static str],
}
impl Algorithm {
    /// Broken by a quantum computer (Shor's algorithm).
    pub fn quantum_vulnerable(&self) -> bool {
        self.info().is_some_and(|i| i.quantum_vulnerable)
    }
    /// The shared table row of this algorithm.
    pub fn info(&self) -> Option<&'static AlgorithmInfo> {
        algorithm_info(self.name)
    }
}
/// Public-key rows come first and in lookup order.
pub const ALGORITHMS: &[Algorithm] = &[
    pk("ECDH", &["ecdh", "createecdh"]),
    pk(
        "ECDSA",
        &["ecdsa", "ecc", "elliptic", "\"ec\"", "'ec'", "ec.", "ec_"],
    ),
    pk("RSA", &["rsa"]),
    pk("DSA", &["dsa", "'dsa'"]),
    pk(
        "DH",
        &["diffiehellman", "dhparam", "dh.", "'dh'", "\"dh\"", "dh_"],
    ),
    weak("MD5", Family::Hash),
    weak("SHA-1", Family::Hash),
    weak("DES", Family::BlockCipher),
    weak("RC4", Family::StreamCipher),
];
const fn weak(name: &'static str, family: Family) -> Algorithm {
    Algorithm {
        name,
        family,
        callee_fragments: &[],
    }
}
const fn pk(name: &'static str, frags: &'static [&'static str]) -> Algorithm {
    Algorithm {
        name,
        family: Family::PublicKey,
        callee_fragments: frags,
    }
}
/// The public-key algorithm an inventory call uses, from the text of the
/// matched call. The callee (everything before the first `(`) is tried
/// first; a call such as `getInstance("RSA")` or `generateKeyPair('ec')` names
/// the algorithm in its first argument, which is tried second. Later
/// arguments are never looked at: they may name another algorithm.
pub fn inventory_algorithm(call_text: &str) -> Option<&'static Algorithm> {
    let (callee, rest) = call_text.split_once('(').unwrap_or((call_text, ""));
    let first_arg = rest.split([',', ')']).next().unwrap_or("");
    [callee, first_arg].into_iter().find_map(|probe| {
        let lower = probe.to_ascii_lowercase();
        ALGORITHMS
            .iter()
            .filter(|a| a.family == Family::PublicKey)
            .find(|a| a.callee_fragments.iter().any(|f| lower.contains(f)))
    })
}
/// Key size in bits named in the text of an inventory call, when a literal
/// gives one. A named `key_size` / `modulusLength` / `bits` wins; otherwise
/// the first plain number of three to five digits that is not a usual public
/// exponent.
pub fn key_size_in(call_text: &str) -> Option<u32> {
    let args = call_text.split_once('(').map_or("", |(_, r)| r);
    let named = Regex::new(r"(?i)(?:key_?size|modulus_?length|bits)\s*[:=]\s*([0-9_]+)").ok()?;
    if let Some(c) = named.captures(args)
        && let Some(n) = parse_u32(c.get(1).map_or("", |m| m.as_str()))
    {
        return Some(n);
    }
    let plain = Regex::new(r"\b([0-9]{3,5})\b").ok()?;
    plain
        .captures_iter(args)
        .filter_map(|c| parse_u32(c.get(1).map_or("", |m| m.as_str())))
        .find(|n| *n != 65537 && *n != 257)
}
fn parse_u32(s: &str) -> Option<u32> {
    s.replace('_', "").parse().ok()
}
// ---- Java transformation strings ----
/// Why a JCA transformation is reported.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Weakness {
    /// A broken cipher or a PBE scheme built on one.
    Cipher(String),
    /// ECB mode on a symmetric cipher.
    Ecb,
    /// A block cipher name with no mode: the provider default is ECB.
    DefaultEcb,
}
impl Weakness {
    /// Short phrase for the Finding description.
    pub fn describe(&self) -> String {
        match self {
            Weakness::Cipher(c) => format!("{c} is a broken or obsolete cipher"),
            Weakness::Ecb => "ECB mode leaks equal plaintext blocks".to_owned(),
            Weakness::DefaultEcb => {
                "the transformation names no mode, so the provider default (ECB) applies".to_owned()
            }
        }
    }
}
/// A parsed `alg[/mode[/padding]]` transformation, upper-cased.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Transformation {
    pub algorithm: String,
    pub mode: Option<String>,
    pub padding: Option<String>,
}
pub fn parse_transformation(s: &str) -> Option<Transformation> {
    let mut it = s.trim().split('/').map(|p| p.trim().to_ascii_uppercase());
    let algorithm = it.next().filter(|a| !a.is_empty())?;
    let mode = it.next().filter(|m| !m.is_empty());
    let padding = it.next().filter(|p| !p.is_empty());
    if it.next().is_some() {
        return None;
    }
    Some(Transformation {
        algorithm,
        mode,
        padding,
    })
}
const WEAK_CIPHERS: &[&str] = &[
    "DES",
    "DESEDE",
    "TRIPLEDES",
    "3DES",
    "RC2",
    "RC4",
    "ARCFOUR",
    "ARC4",
    "BLOWFISH",
    "IDEA",
];
/// Ciphers where the mode is a real choice. `RSA/ECB/...` is a JCA
/// placeholder and is left out on purpose.
const ASYMMETRIC: &[&str] = &["RSA", "EC", "ECIES", "ELGAMAL", "DH", "DSA"];
/// Block ciphers whose bare name defaults to ECB in the JDK providers.
const DEFAULT_ECB: &[&str] = &[
    "AES", "AES_128", "AES_192", "AES_256", "DES", "DESEDE", "BLOWFISH", "RC2", "IDEA", "CAMELLIA",
    "ARIA", "SEED", "TWOFISH",
];
fn is_weak_cipher_name(name: &str) -> bool {
    let base = name.split('_').next().unwrap_or(name);
    WEAK_CIPHERS.contains(&name) || WEAK_CIPHERS.contains(&base)
}
/// The weakness of a transformation, if any. A name the table does not know
/// is not reported.
pub fn weak_transformation(s: &str) -> Option<Weakness> {
    let t = parse_transformation(s)?;
    if let Some(rest) = t.algorithm.strip_prefix("PBEWITH")
        && let Some((_, cipher)) = rest.rsplit_once("AND")
        && is_weak_cipher_name(cipher)
    {
        return Some(Weakness::Cipher(t.algorithm.clone()));
    }
    if is_weak_cipher_name(&t.algorithm) {
        return Some(Weakness::Cipher(t.algorithm));
    }
    if ASYMMETRIC.contains(&t.algorithm.as_str()) {
        return None;
    }
    match t.mode.as_deref() {
        Some("ECB") => Some(Weakness::Ecb),
        None if DEFAULT_ECB.contains(&t.algorithm.as_str()) => Some(Weakness::DefaultEcb),
        _ => None,
    }
}
// ---- same-file constant folding ----
/// Splits `a + b + c` at top-level `+`, ignoring `+` inside string literals.
fn split_plus(s: &str) -> Vec<&str> {
    let mut parts = Vec::new();
    let (mut start, mut quote) = (0, None::<char>);
    let mut prev = '\0';
    for (i, c) in s.char_indices() {
        match quote {
            Some(q) => {
                if c == q && prev != '\\' {
                    quote = None;
                }
            }
            None => {
                if c == '"' {
                    quote = Some(c);
                } else if c == '+' {
                    parts.push(s[start..i].trim());
                    start = i + 1;
                }
            }
        }
        prev = c;
    }
    parts.push(s[start..].trim());
    parts
}
fn string_literal(s: &str) -> Option<&str> {
    let inner = s.strip_prefix('"')?.strip_suffix('"')?;
    // A quote inside would mean this was not one literal.
    (!inner.contains('"') && !inner.contains('\\')).then_some(inner)
}
/// Value of a string expression made of literals and same-file constants.
/// `None` when any part is not known: an unresolved value gives no finding.
pub fn fold_string(expr: &str, source: &str) -> Option<String> {
    fold(expr, source, 0)
}
fn fold(expr: &str, source: &str, depth: u8) -> Option<String> {
    if depth > 4 {
        return None;
    }
    let mut out = String::new();
    for part in split_plus(expr) {
        let part = part
            .trim()
            .trim_start_matches('(')
            .trim_end_matches(')')
            .trim();
        if let Some(lit) = string_literal(part) {
            out.push_str(lit);
        } else {
            out.push_str(&fold(&resolve_constant(part, source)?, source, depth + 1)?);
        }
    }
    Some(out)
}
/// The right-hand side of the one assignment to `name` in the file. Several
/// different assignments make the value unknown.
fn resolve_constant(name: &str, source: &str) -> Option<String> {
    let ident = name.rsplit('.').next()?;
    if ident.is_empty()
        || !ident
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b == b'_')
    {
        return None;
    }
    let re = Regex::new(&format!(
        r"(?m)\b{}\s*=\s*([^;=]+?)\s*;",
        regex::escape(ident)
    ))
    .ok()?;
    let mut values: Vec<String> = re
        .captures_iter(source)
        .filter_map(|c| c.get(1).map(|m| m.as_str().trim().to_owned()))
        .collect();
    values.sort();
    values.dedup();
    (values.len() == 1).then(|| values.remove(0))
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn transformation_rules() {
        let w = |s: &str| weak_transformation(s);
        assert_eq!(w("AES/ECB/PKCS5Padding"), Some(Weakness::Ecb));
        assert_eq!(w("AES"), Some(Weakness::DefaultEcb));
        assert_eq!(w("RSA/ECB/PKCS1Padding"), None);
        assert_eq!(w("AES/GCM/NoPadding"), None);
        assert_eq!(w("ChaCha20-Poly1305"), None);
        assert!(matches!(
            w("DES/CBC/PKCS5Padding"),
            Some(Weakness::Cipher(_))
        ));
        assert!(matches!(w("PBEWithMD5AndDES"), Some(Weakness::Cipher(_))));
        assert_eq!(w("PBEWithHmacSHA256AndAES_128"), None);
        assert!(matches!(w("desede"), Some(Weakness::Cipher(_))));
        assert_eq!(w("a/b/c/d"), None);
        assert_eq!(w(""), None);
    }
    #[test]
    fn folds_literals_constants_and_concatenation() {
        let src = "static final String ALG = \"AES\";\nstatic final String MODE = ALG + \"/ECB\";\nString v = other();\n";
        assert_eq!(fold_string("\"DES\"", src).as_deref(), Some("DES"));
        assert_eq!(fold_string("ALG", src).as_deref(), Some("AES"));
        assert_eq!(
            fold_string("MODE + \"/PKCS5Padding\"", src).as_deref(),
            Some("AES/ECB/PKCS5Padding")
        );
        assert_eq!(fold_string("Consts.ALG", src).as_deref(), Some("AES"));
        assert_eq!(fold_string("v", src), None);
        assert_eq!(fold_string("missing", src), None);
        let two = "String A = \"x\";\nString A = \"y\";\n";
        assert_eq!(fold_string("A", two), None);
        assert_eq!(fold_string("\"a+b\" + \"c\"", ""), Some("a+bc".into()));
    }
    #[test]
    fn self_referencing_constant_terminates() {
        assert_eq!(fold_string("A", "String A = A;\n"), None);
    }
    #[test]
    fn inventory_names_and_sizes() {
        let name = |t: &str| inventory_algorithm(t).map(|a| a.name);
        assert_eq!(
            name("rsa.generate_private_key(public_exponent=65537, key_size=3072)"),
            Some("RSA")
        );
        assert_eq!(name("ecdsa.GenerateKey(c, r)"), Some("ECDSA"));
        assert_eq!(name("crypto.createECDH('x')"), Some("ECDH"));
        assert_eq!(name("KeyPairGenerator.getInstance(\"DSA\")"), Some("DSA"));
        assert_eq!(name("KeyAgreement.getInstance(\"DH\")"), Some("DH"));
        assert_eq!(name("crypto.createDiffieHellman(2048)"), Some("DH"));
        assert_eq!(name("crypto.generateKeyPairSync('ec', {})"), Some("ECDSA"));
        assert_eq!(
            name("Signature.getInstance(\"SHA256withRSA\")"),
            Some("RSA")
        );
        assert_eq!(name("os.path.join(x, \"rsa\")"), None);
        assert_eq!(
            key_size_in("rsa.generate_private_key(public_exponent=65537, key_size=3072)"),
            Some(3072)
        );
        assert_eq!(
            key_size_in("rsa.GenerateKey(rand.Reader, 4096)"),
            Some(4096)
        );
        assert_eq!(
            key_size_in("generateKeyPairSync('rsa', { modulusLength: 2048 })"),
            Some(2048)
        );
        assert_eq!(key_size_in("rsa.generate_private_key(65537, size)"), None);
    }
}
