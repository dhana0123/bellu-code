//! Findings for certificate and key files: expired certificate, weak
//! signature, short RSA key and the public-key inventory (Req 29.6 to 29.11).
use crate::material::{
    Asset, AssetKind, KeyAlg, MIN_CURVE_FIELD_BITS, Parsed, curve_info, date_string,
    datetime_string, days_from_civil, parse_material,
};
use bellu_scan_core::{Artifact, ScanContext, Sink};
use bellu_scan_finding::{
    CodeDetails, CryptoAsset, CryptoAssetKind, CryptoOccurrence, Details, Engine as EngineName,
    Finding, FingerprintSource, LineRange, NewFinding, RelPath, Severity, Warning,
};
pub const RULE_EXPIRED: &str = "crypto.x509.expired-certificate";
pub const RULE_WEAK_SIGNATURE: &str = "crypto.x509.weak-signature";
pub const RULE_SMALL_KEY: &str = "crypto.x509.rsa-small-key";
pub const RULE_INVENTORY: &str = "crypto.x509.inventory";
pub const RULE_WEAK_CURVE: &str = "crypto.x509.weak-curve";
/// Warning code for a certificate or key file that cannot be parsed.
pub const WARN_PARSE_FAILED: &str = "crypto_parse_failed";
/// Environment variable that replaces the clock, for tests: Unix seconds,
/// `YYYY-MM-DD` or `YYYY-MM-DDTHH:MM:SSZ`.
pub const NOW_ENV: &str = "BELLU_SCAN_NOW";
/// The override value as Unix seconds, `Ok(None)` when unset.
pub fn now_override() -> Result<Option<i64>, String> {
    let Ok(v) = std::env::var(NOW_ENV) else {
        return Ok(None);
    };
    parse_clock(&v).map(Some).ok_or_else(|| {
        format!("{NOW_ENV}=`{v}` is not Unix seconds, YYYY-MM-DD or YYYY-MM-DDTHH:MM:SSZ")
    })
}
fn parse_clock(v: &str) -> Option<i64> {
    let v = v.trim();
    if let Ok(n) = v.parse::<i64>() {
        return Some(n);
    }
    let (date, time) = match v.split_once('T') {
        Some((d, t)) => (d, Some(t.strip_suffix('Z')?)),
        None => (v, None),
    };
    let mut p = date.split('-');
    let (y, m, d) = (
        p.next()?.parse().ok()?,
        p.next()?.parse().ok()?,
        p.next()?.parse().ok()?,
    );
    if p.next().is_some() || !(1..=12).contains(&m) || !(1..=31).contains(&d) {
        return None;
    }
    let mut secs = days_from_civil(y, m, d) * 86_400;
    if let Some(t) = time {
        let mut p = t.split(':');
        let (h, mi, s): (i64, i64, i64) = (
            p.next()?.parse().ok()?,
            p.next()?.parse().ok()?,
            p.next().unwrap_or("0").parse().ok()?,
        );
        if p.next().is_some() || h > 23 || mi > 59 || s > 60 {
            return None;
        }
        secs += h * 3600 + mi * 60 + s;
    }
    Some(secs)
}
/// The one clock of a run: the override or the system time.
pub fn run_clock() -> Result<i64, String> {
    if let Some(n) = now_override()? {
        return Ok(n);
    }
    Ok(std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .ok()
        .and_then(|d| i64::try_from(d.as_secs()).ok())
        .unwrap_or(0))
}
/// Metadata of the five `crypto.x509.*` checks, which have no rule file, for
/// `RulePack::register_checks` so `--rules` and `--exclude-rules` accept them.
pub fn builtin_checks() -> Vec<bellu_scan_rules::RuleMeta> {
    let meta = |id: &str, title: &str, severity: Severity, cwe: &str| bellu_scan_rules::RuleMeta {
        id: id.to_owned(),
        title: Some(title.to_owned()),
        message: title.to_owned(),
        severity,
        cwe: vec![cwe.to_owned()],
        owasp: Vec::new(),
        tags: vec!["crypto".to_owned()],
        languages: Vec::new(),
        author: "bellu-scan-maintainers".to_owned(),
        source: bellu_scan_rules::RULE_SOURCE.to_owned(),
        resolution: None,
        engine: EngineName::Crypto,
        kind: bellu_scan_finding::Kind::Code,
    };
    vec![
        meta(
            RULE_EXPIRED,
            "Expired certificate",
            Severity::Medium,
            "CWE-324",
        ),
        meta(
            RULE_WEAK_SIGNATURE,
            "Certificate signed with a broken hash",
            Severity::Medium,
            "CWE-328",
        ),
        meta(
            RULE_SMALL_KEY,
            "RSA key shorter than 2048 bits",
            Severity::High,
            "CWE-326",
        ),
        meta(
            RULE_WEAK_CURVE,
            "Elliptic curve with less than 112 bits of security",
            Severity::High,
            "CWE-326",
        ),
        meta(
            RULE_INVENTORY,
            "Quantum-vulnerable public-key algorithm in use",
            Severity::Info,
            "CWE-327",
        ),
    ]
}
/// Reads, parses and checks one candidate file.
pub fn scan_material(ctx: &ScanContext, rel: &RelPath, now: i64, sink: &mut dyn Sink) {
    let bytes = match crate::read_candidate(&ctx.target_root, rel) {
        Ok(b) => b,
        Err(w) => return sink.warning(w),
    };
    match parse_material(&bytes) {
        Parsed::Skipped => {}
        Parsed::Failed => sink.warning(
            Warning::new(
                WARN_PARSE_FAILED,
                format!(
                    "{} looks like a certificate or key file but cannot be parsed",
                    rel.as_str()
                ),
            )
            .with_file(rel.clone()),
        ),
        Parsed::Assets(assets) => {
            for (i, a) in assets.iter().enumerate() {
                findings_for(ctx, rel, i, a, now, sink);
            }
            sink.artifact(Artifact::CryptoAssets(
                assets.iter().map(|a| crypto_asset(rel, a)).collect(),
            ));
        }
    }
}
/// The Report entry of one parsed asset (input of the CBOM).
fn crypto_asset(rel: &RelPath, a: &Asset) -> CryptoAsset {
    CryptoAsset {
        kind: match a.kind {
            AssetKind::Certificate => CryptoAssetKind::Certificate,
            AssetKind::PublicKey => CryptoAssetKind::PublicKey,
            AssetKind::PrivateKey => CryptoAssetKind::PrivateKey,
        },
        format: a.format,
        algorithm: a.alg.name().to_owned(),
        oid: a.oid.clone(),
        key_bits: a.bits,
        curve: a.curve.map(str::to_owned),
        signature_algorithm: a.signature.as_ref().and_then(|(_, n)| n.map(str::to_owned)),
        signature_oid: a.signature.as_ref().map(|(o, _)| o.clone()),
        not_after: a.not_after.map(datetime_string),
        key_digest: a.key_digest.clone(),
        quantum_vulnerable: bellu_scan_finding::algorithm_info(a.alg.name())
            .is_none_or(|i| i.quantum_vulnerable),
        occurrences: vec![CryptoOccurrence {
            file: rel.clone(),
            line: a.line,
        }],
    }
}
fn what(a: &Asset) -> String {
    let kind = match a.kind {
        AssetKind::Certificate => "certificate",
        AssetKind::PublicKey => "public key",
        AssetKind::PrivateKey => "private key",
    };
    let mut s = format!("{kind}, {}", a.alg.name());
    match (a.bits, a.curve) {
        (Some(b), _) => s.push_str(&format!(" {b} bits")),
        (None, Some(c)) => s.push_str(&format!(" {c}")),
        _ => {}
    }
    s
}
#[allow(clippy::too_many_arguments)]
fn push(
    sink: &mut dyn Sink,
    rel: &RelPath,
    idx: usize,
    a: &Asset,
    rule: &str,
    title: &str,
    description: String,
    severity: Severity,
    evidence: String,
    cwe: &str,
    pqc: bool,
) {
    let Ok(lines) = LineRange::new(a.line, a.line) else {
        return;
    };
    let mut tags = vec![cwe.to_owned(), "crypto".to_owned()];
    if pqc {
        tags.push("pqc-inventory".to_owned());
    }
    tags.sort();
    tags.dedup();
    let fingerprint = format!("{rule}:{idx}:{evidence}");
    let f = NewFinding {
        rule_id: rule.to_owned(),
        title: title.to_owned(),
        description,
        severity,
        file: rel.clone(),
        lines,
        evidence,
        fingerprint: FingerprintSource::Snippet(&fingerprint),
        tags,
        engines: vec![EngineName::Crypto],
        resolution: None,
        details: Details::Code(CodeDetails {
            language: "x509".to_owned(),
            cwe: cwe.to_owned(),
            trace: Vec::new(),
            context: None,
        }),
    };
    if let Ok(f) = Finding::new(f) {
        sink.finding(f.into());
    }
}
fn findings_for(
    ctx: &ScanContext,
    rel: &RelPath,
    idx: usize,
    a: &Asset,
    now: i64,
    sink: &mut dyn Sink,
) {
    let desc = what(a);
    if ctx.check_enabled(RULE_EXPIRED)
        && a.kind == AssetKind::Certificate
        && let Some(na) = a.not_after
        && na < now
    {
        push(
            sink,
            rel,
            idx,
            a,
            RULE_EXPIRED,
            "Expired certificate",
            format!(
                "The certificate expired on {}. Replace it.",
                date_string(na)
            ),
            Severity::Medium,
            format!("{desc}, notAfter {}", date_string(na)),
            "CWE-324",
            false,
        );
    }
    if ctx.check_enabled(RULE_WEAK_SIGNATURE)
        && let Some((hash, name)) = a.weak_sig
    {
        push(
            sink,
            rel,
            idx,
            a,
            RULE_WEAK_SIGNATURE,
            "Certificate signed with a broken hash",
            format!(
                "The certificate is signed with {} ({name}). Reissue it with SHA-256 or stronger.",
                hash.name()
            ),
            Severity::Medium,
            format!("{desc}, signature {name}"),
            "CWE-328",
            false,
        );
    }
    if ctx.check_enabled(RULE_SMALL_KEY)
        && a.alg == KeyAlg::Rsa
        && let Some(bits) = a.bits
        && bits < 2048
    {
        push(
            sink,
            rel,
            idx,
            a,
            RULE_SMALL_KEY,
            "RSA key shorter than 2048 bits",
            format!(
                "The RSA key has {bits} bits. Keys shorter than 2048 bits can be factored with moderate resources."
            ),
            Severity::High,
            desc.clone(),
            "CWE-326",
            false,
        );
    }
    if ctx.check_enabled(RULE_WEAK_CURVE)
        && let Some(name) = a.curve
        && let Some(c) = curve_info(name)
        && c.field_bits < MIN_CURVE_FIELD_BITS
    {
        push(
            sink,
            rel,
            idx,
            a,
            RULE_WEAK_CURVE,
            "Elliptic curve with less than 112 bits of security",
            format!(
                "The key uses {name}, a {}-bit curve with about {} bits of security. NIST SP 800-57 allows 112 bits at the least; use P-256 or stronger.",
                c.field_bits,
                c.field_bits / 2
            ),
            Severity::High,
            desc.clone(),
            "CWE-326",
            false,
        );
    }
    if ctx.check_enabled(RULE_INVENTORY)
        && matches!(
            a.alg,
            KeyAlg::Rsa
                | KeyAlg::Ec
                | KeyAlg::Dsa
                | KeyAlg::Ed25519
                | KeyAlg::Ed448
                | KeyAlg::X25519
                | KeyAlg::X448
                | KeyAlg::Dh
        )
    {
        push(
            sink,
            rel,
            idx,
            a,
            RULE_INVENTORY,
            "Quantum-vulnerable public-key algorithm in use",
            format!(
                "{} is a public-key algorithm that a quantum computer can break. Listed for cryptographic inventory.",
                a.alg.name()
            ),
            Severity::Info,
            desc,
            "CWE-327",
            true,
        );
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn clock_formats() {
        assert_eq!(parse_clock("0"), Some(0));
        assert_eq!(parse_clock("1970-01-02"), Some(86_400));
        assert_eq!(parse_clock("1970-01-01T01:00:30Z"), Some(3630));
        assert_eq!(parse_clock("1970-13-01"), None);
        assert_eq!(parse_clock("yesterday"), None);
        assert_eq!(parse_clock("1970-01-01T25:00:00Z"), None);
    }
}
