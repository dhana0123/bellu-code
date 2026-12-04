//! `--hash-files` (Req 12.13): the SHA-256 digest of every package file the
//! SBOM names, as a file inventory in the CycloneDX and SPDX JSON output.
//!
//! The Output crate writes the document; this module reads the files and adds
//! the entries to the finished document value, so no format code depends on
//! the flag.
use std::collections::BTreeSet;
use std::path::Path;

use serde_json::{Value, json};
use sha2::{Digest, Sha256};

use crate::model::ParseCtx;
use crate::util::read_in_target;

/// The digests of one file below the Target.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FileDigest {
    /// Target-relative `/` path.
    pub path: String,
    pub size: u64,
    /// Lower-case hex.
    pub sha256: String,
    /// SPDX 2.3 requires a SHA-1 checksum on every file entry.
    pub sha1: String,
}

/// Why a file is not in the inventory.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Unhashed {
    pub path: String,
    pub reason: String,
}

/// Hashes the files at `paths` (Target-relative, `/` separated) below `root`.
/// A path is listed once, in sorted order. A file that is missing, outside the
/// Target (a `..` path or a symlink out), not a regular file or larger than
/// `max_size` goes to the second list instead.
pub fn hash_files<'a>(
    root: &Path,
    paths: impl IntoIterator<Item = &'a str>,
    max_size: u64,
) -> (Vec<FileDigest>, Vec<Unhashed>) {
    let sorted: BTreeSet<&str> = paths.into_iter().collect();
    let ctx = ParseCtx {
        path: "",
        root: Some(root),
        max_file_size: max_size,
    };
    let mut files = Vec::new();
    let mut skipped = Vec::new();
    for path in sorted {
        match read_in_target(&ctx, path) {
            Ok(Some(bytes)) => files.push(FileDigest {
                path: path.to_owned(),
                size: bytes.len() as u64,
                sha256: hex(&Sha256::digest(&bytes)),
                sha1: hex(&sha1(&bytes)),
            }),
            Ok(None) => skipped.push(Unhashed {
                path: path.to_owned(),
                reason: "not a readable file below the target".to_owned(),
            }),
            Err(reason) => skipped.push(Unhashed {
                path: path.to_owned(),
                reason,
            }),
        }
    }
    (files, skipped)
}

fn hex(bytes: &[u8]) -> String {
    use std::fmt::Write;
    bytes.iter().fold(String::new(), |mut s, b| {
        let _ = write!(s, "{b:02x}");
        s
    })
}

/// SHA-1 (RFC 3174), only for the SPDX checksum field.
fn sha1(data: &[u8]) -> [u8; 20] {
    let mut h: [u32; 5] = [
        0x6745_2301,
        0xEFCD_AB89,
        0x98BA_DCFE,
        0x1032_5476,
        0xC3D2_E1F0,
    ];
    let mut msg = data.to_vec();
    msg.push(0x80);
    while msg.len() % 64 != 56 {
        msg.push(0);
    }
    msg.extend_from_slice(&((data.len() as u64).wrapping_mul(8)).to_be_bytes());
    for chunk in msg.chunks_exact(64) {
        let mut w = [0u32; 80];
        for (i, word) in chunk.chunks_exact(4).enumerate() {
            w[i] = u32::from_be_bytes([word[0], word[1], word[2], word[3]]);
        }
        for i in 16..80 {
            w[i] = (w[i - 3] ^ w[i - 8] ^ w[i - 14] ^ w[i - 16]).rotate_left(1);
        }
        let [mut a, mut b, mut c, mut d, mut e] = h;
        for (i, wi) in w.iter().enumerate() {
            let (f, k) = match i {
                0..=19 => ((b & c) | (!b & d), 0x5A82_7999),
                20..=39 => (b ^ c ^ d, 0x6ED9_EBA1),
                40..=59 => ((b & c) | (b & d) | (c & d), 0x8F1B_BCDC),
                _ => (b ^ c ^ d, 0xCA62_C1D6),
            };
            let t = a
                .rotate_left(5)
                .wrapping_add(f)
                .wrapping_add(e)
                .wrapping_add(k)
                .wrapping_add(*wi);
            e = d;
            d = c;
            c = b.rotate_left(30);
            b = a;
            a = t;
        }
        for (x, y) in h.iter_mut().zip([a, b, c, d, e]) {
            *x = x.wrapping_add(y);
        }
    }
    let mut out = [0u8; 20];
    for (i, x) in h.iter().enumerate() {
        out[i * 4..i * 4 + 4].copy_from_slice(&x.to_be_bytes());
    }
    out
}

/// Adds one `file` component per entry to a CycloneDX JSON document.
/// `Err` when the value is not a CycloneDX document.
pub fn add_to_cyclonedx(doc: &mut Value, files: &[FileDigest]) -> Result<(), String> {
    let components = doc
        .get_mut("components")
        .and_then(Value::as_array_mut)
        .ok_or("the CycloneDX document has no `components` array")?;
    components.extend(files.iter().map(|f| {
        json!({
            "type": "file",
            "bom-ref": format!("file:{}", f.path),
            "name": f.path,
            "hashes": [{ "alg": "SHA-256", "content": f.sha256 }],
        })
    }));
    Ok(())
}

/// Adds `files` entries (SHA-256 and SHA-1 checksums) and `CONTAINS`
/// relationships from the document to an SPDX 2.3 JSON document.
pub fn add_to_spdx(doc: &mut Value, files: &[FileDigest]) -> Result<(), String> {
    let root = doc
        .get("SPDXID")
        .and_then(Value::as_str)
        .ok_or("the SPDX document has no `SPDXID`")?
        .to_owned();
    let obj = doc
        .as_object_mut()
        .ok_or("the SPDX document is not an object")?;
    let entries: Vec<Value> = files
        .iter()
        .enumerate()
        .map(|(i, f)| {
            json!({
                "SPDXID": format!("SPDXRef-File-{}", i + 1),
                "fileName": format!("./{}", f.path),
                "checksums": [
                    { "algorithm": "SHA1", "checksumValue": f.sha1 },
                    { "algorithm": "SHA256", "checksumValue": f.sha256 },
                ],
                "licenseConcluded": "NOASSERTION",
                "copyrightText": "NOASSERTION",
            })
        })
        .collect();
    let relations: Vec<Value> = (1..=files.len())
        .map(|i| {
            json!({
                "spdxElementId": root,
                "relationshipType": "CONTAINS",
                "relatedSpdxElement": format!("SPDXRef-File-{i}"),
            })
        })
        .collect();
    if !entries.is_empty() {
        obj.insert("files".to_owned(), Value::Array(entries));
    }
    let rels = obj
        .entry("relationships")
        .or_insert_with(|| Value::Array(Vec::new()))
        .as_array_mut()
        .ok_or("`relationships` is not an array")?;
    rels.extend(relations);
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sha1_known_vectors() {
        assert_eq!(hex(&sha1(b"")), "da39a3ee5e6b4b0d3255bfef95601890afd80709");
        assert_eq!(
            hex(&sha1(b"abc")),
            "a9993e364706816aba3e25717850c26c9cd0d89d"
        );
        // Two blocks: the padding does not fit the first one.
        assert_eq!(
            hex(&sha1(
                b"abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq"
            )),
            "84983e441c3bd26ebaae4aa1f95129e5e54670f1"
        );
    }

    #[test]
    fn sha256_known_vector() {
        assert_eq!(
            hex(&Sha256::digest(b"abc")),
            "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
        );
    }

    #[test]
    fn hashes_sorted_distinct_files_and_reports_the_rest() {
        let dir = std::env::temp_dir().join(format!("bellu-sbom-files-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(dir.join("a")).unwrap();
        std::fs::write(dir.join("a/x.lock"), "abc").unwrap();
        std::fs::write(dir.join("big.lock"), "0123456789").unwrap();
        let (files, skipped) = hash_files(
            &dir,
            [
                "a/x.lock",
                "a/x.lock",
                "missing.lock",
                "../up.lock",
                "a",
                "big.lock",
            ],
            5,
        );
        let _ = std::fs::remove_dir_all(&dir);
        assert_eq!(files.len(), 1, "{files:?}");
        assert_eq!(files[0].path, "a/x.lock");
        assert_eq!(files[0].size, 3);
        assert_eq!(files[0].sha1, "a9993e364706816aba3e25717850c26c9cd0d89d");
        let names: Vec<&str> = skipped.iter().map(|u| u.path.as_str()).collect();
        assert_eq!(names, ["../up.lock", "a", "big.lock", "missing.lock"]);
    }

    #[test]
    fn documents_without_the_expected_shape_are_rejected() {
        let f = [FileDigest {
            path: "p".into(),
            size: 1,
            sha256: "s".into(),
            sha1: "t".into(),
        }];
        assert!(add_to_cyclonedx(&mut json!({"components": 1}), &f).is_err());
        assert!(add_to_spdx(&mut json!([]), &f).is_err());
        let mut spdx = json!({"SPDXID": "SPDXRef-DOCUMENT"});
        add_to_spdx(&mut spdx, &f).unwrap();
        assert_eq!(spdx["files"][0]["fileName"], "./p");
        assert_eq!(
            spdx["relationships"][0]["relatedSpdxElement"],
            "SPDXRef-File-1"
        );
        // No files: the document is left as it was.
        let mut same = json!({"SPDXID": "SPDXRef-DOCUMENT", "relationships": []});
        add_to_spdx(&mut same, &[]).unwrap();
        assert_eq!(
            same,
            json!({"SPDXID": "SPDXRef-DOCUMENT", "relationships": []})
        );
    }
}
