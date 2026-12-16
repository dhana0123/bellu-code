//! Non_Data_File check (Requirement 2).
//!
//! A Non_Data_File holds no application data: a package manifest or
//! lockfile, a license or notice text, an SVG, or a legal page. PII rules
//! skip these files; Secret_Rules still run on them.

/// Manifest and lockfile names, lowercased, matched exactly (Req 2.3).
const MANIFESTS: &[&str] = &[
    "package.json",
    "package-lock.json",
    "bun.lock",
    "bun.lockb",
    "yarn.lock",
    "pnpm-lock.yaml",
    "cargo.toml",
    "cargo.lock",
    "go.mod",
    "go.sum",
    "poetry.lock",
    "pipfile.lock",
    "pyproject.toml",
    "gemfile.lock",
    "composer.json",
    "composer.lock",
    "pom.xml",
];

/// Manifest extensions (`*.gemspec`, `*.nuspec`).
const MANIFEST_EXTS: &[&str] = &[".gemspec", ".nuspec"];

/// License and notice name prefixes, lowercased (`LICENSE*` and friends).
const LICENSE_PREFIXES: &[&str] = &[
    "license",
    "licence",
    "notice",
    "copying",
    "authors",
    "contributors",
];

/// Single legal words (Req 2.4). `privacy-policy` is covered by `privacy`.
const LEGAL_WORDS: &[&str] = &["privacy", "terms", "tos", "legal"];

/// True for a manifest, lockfile, license or notice text, SVG, or legal page.
///
/// `rel` is the scan-root-relative path with `/` as the separator. Name
/// rules look at the last segment only; the legal check also looks at the
/// immediate parent dir name.
pub fn is_non_data_file(rel: &str) -> bool {
    let mut segs = rel.rsplit('/');
    let name = segs.next().unwrap_or("");
    let parent = segs.next().unwrap_or("");
    let lower = name.to_ascii_lowercase();

    if MANIFESTS.contains(&lower.as_str()) || MANIFEST_EXTS.iter().any(|e| lower.ends_with(e)) {
        return true;
    }
    if LICENSE_PREFIXES.iter().any(|p| lower.starts_with(p))
        || lower.ends_with(".license")
        || (lower.ends_with(".txt") && lower.contains("license"))
    {
        return true;
    }
    if lower.ends_with(".svg") {
        return true;
    }
    is_legal_name(name) || is_legal_name(parent)
}

/// True when `name` holds a legal word as a whole word.
fn is_legal_name(name: &str) -> bool {
    let words = split_words(name);
    words.iter().any(|w| LEGAL_WORDS.contains(&w.as_str()))
        || words
            .windows(2)
            .any(|p| p[0] == "privacy" && p[1] == "policy")
}

/// Split at `-`, `_`, `.`, space and before an uppercase letter that
/// follows a lowercase letter. Words are lowercased; empty words dropped.
fn split_words(name: &str) -> Vec<String> {
    let mut words = Vec::new();
    let mut cur = String::new();
    let mut prev_lower = false;
    for c in name.chars() {
        if matches!(c, '-' | '_' | '.' | ' ') {
            if !cur.is_empty() {
                words.push(std::mem::take(&mut cur));
            }
            prev_lower = false;
            continue;
        }
        if c.is_uppercase() && prev_lower && !cur.is_empty() {
            words.push(std::mem::take(&mut cur));
        }
        prev_lower = c.is_lowercase();
        cur.extend(c.to_lowercase());
    }
    if !cur.is_empty() {
        words.push(cur);
    }
    words
}

#[cfg(test)]
mod tests {
    use super::is_non_data_file;

    #[test]
    fn manifests_and_lockfiles() {
        for p in [
            "Package.JSON",
            "web/package-lock.json",
            "Cargo.lock",
            "a/b/go.sum",
            "foo.gemspec",
            "pkg/My.Lib.NUSPEC",
            "pom.xml",
        ] {
            assert!(is_non_data_file(p), "{p}");
        }
        assert!(!is_non_data_file("package.json/data.txt"));
        assert!(!is_non_data_file("src/package.ts"));
    }

    #[test]
    fn license_notice_and_svg() {
        for p in [
            "license.md",
            "LICENSE",
            "docs/Notice.txt",
            "COPYING.LESSER",
            "AUTHORS",
            "third/mit-license.txt",
            "x.license",
            "icons/ICON.SVG",
        ] {
            assert!(is_non_data_file(p), "{p}");
        }
        assert!(!is_non_data_file("license/data.csv"));
        assert!(!is_non_data_file("src/license.ts.bak/x.json"));
    }

    #[test]
    fn legal_words() {
        for p in [
            "privacy-policy.html",
            "terms_of_service.md",
            "PrivacyPolicy.tsx",
            "legal/index.md",
            "pages/TOS.md",
        ] {
            assert!(is_non_data_file(p), "{p}");
        }
        for p in [
            "photos/list.txt",
            "determine.ts",
            "legal/2024/list.md",
            "src/data.txt",
        ] {
            assert!(!is_non_data_file(p), "{p}");
        }
    }

    // Feature: scan-noise-and-bom, Property 4: Non_Data_File name rules
    // **Validates: Requirements 2.3, 2.4**
    mod property4 {
        use super::is_non_data_file;
        use proptest::prelude::*;

        /// Tokens for a last segment: manifests, license names, SVGs, legal
        /// words, traps holding legal letters inside a longer word, plain words.
        const TOKENS: &[&str] = &[
            "package.json", "cargo.lock", "go.sum", "pom.xml", "lib.gemspec",
            "license", "notice", "copying", "mit-license.txt", "icon.svg",
            "privacy", "policy", "terms", "tos", "legal", "of", "service",
            "determine", "photos", "stops", "terminal", "legalese", "data",
            "list", "index", "md", "txt", "ts", "json", "html",
        ];
        /// Dir names, including ones that would match if they were the parent.
        const DIRS: &[&str] = &[
            "src", "legal", "Privacy", "terms", "docs", "package.json",
            "LICENSE", "web", "a", "TOS", "photos", "x.svg",
        ];
        /// Words for the whole-word legal rule. None of them hits a manifest,
        /// license or SVG rule, so only the legal rule decides.
        const WORDS: &[&str] = &[
            "privacy", "terms", "tos", "legal", "policy", "of", "service",
            "determine", "photos", "stops", "terminal", "legalese", "data",
            "page", "index", "list", "user", "atos", "termsx", "illegal",
        ];
        const LEGAL: &[&str] = &["privacy", "terms", "tos", "legal"];

        /// Case change that keeps word boundaries: whole token lower,
        /// upper, or first letter upper.
        fn recase(s: &str, mode: u8) -> String {
            match mode % 3 {
                0 => s.to_ascii_lowercase(),
                1 => s.to_ascii_uppercase(),
                _ => {
                    let mut c = s.chars();
                    match c.next() {
                        Some(f) => f.to_ascii_uppercase().to_string() + c.as_str(),
                        None => String::new(),
                    }
                }
            }
        }

        fn seg_tokens() -> impl Strategy<Value = Vec<(usize, char)>> {
            prop::collection::vec(
                (0..TOKENS.len(), prop::sample::select(vec!['-', '_', '.', ' '])),
                1..4,
            )
        }

        fn build(tokens: &[(usize, char)], modes: &[u8]) -> String {
            let mut out = String::new();
            for (i, (t, sep)) in tokens.iter().enumerate() {
                if i > 0 {
                    out.push(*sep);
                }
                out.push_str(&recase(TOKENS[*t], modes.get(i).copied().unwrap_or(0)));
            }
            out
        }

        fn dirs(max: usize) -> impl Strategy<Value = Vec<String>> {
            prop::collection::vec(prop::sample::select(DIRS).prop_map(str::to_string), 0..max)
        }

        proptest! {
            #![proptest_config(ProptestConfig::with_cases(200))]

            /// Changing the case of the last segment does not change the answer.
            #[test]
            fn last_segment_case_is_ignored(
                toks in seg_tokens(),
                m1 in prop::collection::vec(0u8..3, 4),
                m2 in prop::collection::vec(0u8..3, 4),
                prefix in dirs(4),
            ) {
                let mut base = prefix.join("/");
                if !base.is_empty() { base.push('/'); }
                let a = format!("{base}{}", build(&toks, &m1));
                let b = format!("{base}{}", build(&toks, &m2));
                prop_assert_eq!(is_non_data_file(&a), is_non_data_file(&b), "{} vs {}", a, b);
            }

            /// Adding or changing dirs above the immediate parent does not
            /// change the answer.
            #[test]
            fn ancestors_are_ignored(
                toks in seg_tokens(),
                modes in prop::collection::vec(0u8..3, 4),
                parent in prop::option::of(prop::sample::select(DIRS)),
                up1 in dirs(4),
                up2 in dirs(4),
            ) {
                let name = build(&toks, &modes);
                let tail = match parent {
                    Some(p) => format!("{p}/{name}"),
                    None => name.clone(),
                };
                // Without a parent, an ancestor would become the parent.
                prop_assume!(parent.is_some() || (up1.is_empty() && up2.is_empty()));
                let a = if up1.is_empty() { tail.clone() } else { format!("{}/{tail}", up1.join("/")) };
                let b = if up2.is_empty() { tail.clone() } else { format!("{}/{tail}", up2.join("/")) };
                prop_assert_eq!(is_non_data_file(&a), is_non_data_file(&b), "{} vs {}", a, b);
            }

            /// A name built from words is legal exactly when one word is a
            /// legal word, as a file name and as the parent dir name.
            #[test]
            fn legal_iff_whole_word(
                words in prop::collection::vec(prop::sample::select(WORDS), 1..5),
                join in 0u8..5,
                as_parent in any::<bool>(),
            ) {
                let name = match join {
                    0 => words.join("-"),
                    1 => words.join("_"),
                    2 => words.join("."),
                    3 => words.join(" "),
                    _ => words
                        .iter()
                        .enumerate()
                        .map(|(i, w)| if i == 0 { w.to_string() } else { recase(w, 2) })
                        .collect(),
                };
                let path = if as_parent { format!("x/{name}/data.csv") } else { format!("src/{name}") };
                let expected = words.iter().any(|w| LEGAL.contains(w));
                prop_assert_eq!(is_non_data_file(&path), expected, "{}", path);
            }
        }
    }
}
