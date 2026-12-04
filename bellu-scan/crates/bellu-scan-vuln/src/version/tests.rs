//! Fixtures written from the edge-case list in `~/scanner-ref/notes/vuln.md`.

use std::cmp::Ordering;

use super::{Scheme, normalize_name};

fn cmp(s: Scheme, a: &str, b: &str) -> Ordering {
    let pa = s.parse(a).unwrap_or_else(|e| panic!("{e}"));
    let pb = s.parse(b).unwrap_or_else(|e| panic!("{e}"));
    pa.cmp(&pb)
}

/// Every adjacent pair is strictly ascending, and so is every later pair.
fn ascending(s: Scheme, list: &[&str]) {
    for (i, a) in list.iter().enumerate() {
        for b in &list[i + 1..] {
            assert_eq!(cmp(s, a, b), Ordering::Less, "{a} < {b}");
            assert_eq!(cmp(s, b, a), Ordering::Greater, "{b} > {a}");
        }
    }
}

fn same(s: Scheme, list: &[&str]) {
    for a in list {
        for b in list {
            assert_eq!(cmp(s, a, b), Ordering::Equal, "{a} = {b}");
        }
    }
}

#[test]
fn semver_prerelease_and_build() {
    ascending(
        Scheme::Semver,
        &[
            "1.0.0-alpha",
            "1.0.0-alpha.1",
            "1.0.0-alpha.beta",
            "1.0.0-beta",
            "1.0.0-beta.2",
            "1.0.0-beta.11",
            "1.0.0-rc.1",
            "1.0.0",
            "1.0.1",
            "1.10.0",
        ],
    );
    same(
        Scheme::Semver,
        &["1.0.0", "1.0.0+build5", "v1.0.0", "1.0", "1"],
    );
}

#[test]
fn semver_large_numbers_do_not_overflow() {
    ascending(
        Scheme::Semver,
        &[
            "1.99999999999999999999999.0",
            "1.100000000000000000000000.0",
        ],
    );
}

#[test]
fn go_fixups() {
    same(Scheme::Go, &["go1.24.1", "1.24.1", "v1.24.1"]);
    same(
        Scheme::Go,
        &["v2.0.0+incompatible", "v2.0.0+incompatible+dirty", "2.0.0"],
    );
    ascending(Scheme::Go, &["9.6.0b1", "9.6.0"]);
    ascending(Scheme::Go, &["go1.21rc2", "go1.21.0"]);
    ascending(
        Scheme::Go,
        &[
            "v0.0.0-20200101000000-aaaaaaaaaaaa",
            "v0.0.0-20210101000000-bbbbbbbbbbbb",
            "v0.1.0",
        ],
    );
    assert!(Scheme::Go.parse("(devel)").is_err());
}

#[test]
fn maven_runtime_suffix_and_qualifiers() {
    same(
        Scheme::Maven,
        &["12.10.2.jre11", "12.10.2.JDK17", "12.10.2"],
    );
    // Digits are required, so `.jre` stays a qualifier and sorts after the bare version.
    assert_eq!(
        cmp(Scheme::Maven, "12.10.2.jre", "12.10.2"),
        Ordering::Greater
    );
    // A suffix that is not at the end is kept, so `jre` stays an unknown qualifier.
    assert_eq!(
        cmp(Scheme::Maven, "12.10.2.jre11-SNAPSHOT", "12.10.2"),
        Ordering::Greater
    );
    same(Scheme::Maven, &["1.0", "1.0.0", "1.0-ga", "1.0-final", "1"]);
    ascending(
        Scheme::Maven,
        &[
            "1.0-alpha1",
            "1.0-beta1",
            "1.0-milestone1",
            "1.0-rc1",
            "1.0-SNAPSHOT",
            "1.0",
            "1.0-sp1",
        ],
    );
    same(
        Scheme::Maven,
        &["1.0.0-rc1", "1.0-rc1", "1.0rc1", "1.0-cr1"],
    );
    same(Scheme::Maven, &["1.0-a1", "1.0-alpha-1"]);
}

#[test]
fn pep440_ordering() {
    ascending(
        Scheme::Pep440,
        &[
            "1.0.dev1",
            "1.0a1",
            "1.0b2",
            "1.0rc1",
            "1.0",
            "1.0.post1",
            "1.1",
            "1!0.5",
        ],
    );
    ascending(Scheme::Pep440, &["9.9", "1!0.5"]);
    same(Scheme::Pep440, &["1.0", "1.0.0", "v1.0", "1.0.0.0"]);
    same(
        Scheme::Pep440,
        &["1.0RC1", "1.0-c1", "1.0.rc.1", "1.0_pre1"],
    );
    same(Scheme::Pep440, &["1.0.post1", "1.0-1", "1.0.rev1", "1.0r1"]);
    ascending(Scheme::Pep440, &["1.0a1.dev1", "1.0a1", "1.0a1.post1"]);
    // Dev-only release sorts below every prerelease of the same release.
    ascending(Scheme::Pep440, &["1.0.dev9", "1.0a0"]);
}

#[test]
fn pep440_local_part() {
    let s = Scheme::Pep440;
    let installed = s.parse("1.0+abc").unwrap();
    // Against a bound without a local part the local segment is ignored.
    assert_eq!(
        installed.cmp_to_bound(&s.parse("1.0").unwrap()),
        Ordering::Equal
    );
    // Against a bound with a local part the comparison is exact.
    assert_eq!(
        installed.cmp_to_bound(&s.parse("1.0+abd").unwrap()),
        Ordering::Less
    );
    // The plain order still puts local versions above the public one.
    assert_eq!(cmp(s, "1.0+abc", "1.0"), Ordering::Greater);
}

#[test]
fn pep440_rejects_legacy_strings() {
    for bad in ["", "abc", "1.0.foo", "1..0", "1.0+", "1.0 beta"] {
        assert!(Scheme::Pep440.parse(bad).is_err(), "{bad}");
    }
}

#[test]
fn rubygems_ordering() {
    same(Scheme::RubyGems, &["1.0.0", "1", "1.0"]);
    ascending(Scheme::RubyGems, &["1.0.a", "1.0"]);
    ascending(Scheme::RubyGems, &["1.0.0.rc1", "1.0.0"]);
    ascending(Scheme::RubyGems, &["1.0.a", "1.0.b", "1.0.b1", "1.0.0.1"]);
    // A digit/letter boundary starts a new segment.
    same(Scheme::RubyGems, &["1.0.0rc1", "1.0.0.rc.1", "1.0.0.rc1"]);
    same(Scheme::RubyGems, &["1.0-rc1", "1.0.pre.rc1"]);
    assert!(Scheme::RubyGems.parse("abc").is_err());
}

#[test]
fn nuget_ordering() {
    same(Scheme::NuGet, &["1.0.0.0", "1.0.0", "1.0"]);
    same(Scheme::NuGet, &["1.0.0-Beta", "1.0.0-beta"]);
    ascending(
        Scheme::NuGet,
        &["1.0.0-alpha", "1.0.0-beta", "1.0.0", "1.0.0.1"],
    );
    assert!(Scheme::NuGet.parse("1.2.3.4.5").is_err());
}

#[test]
fn unparseable_inputs_error() {
    for (s, bad) in [
        (Scheme::Semver, ""),
        (Scheme::Semver, "latest"),
        (Scheme::Semver, "1.2.3.4"),
        (Scheme::Maven, ""),
        (Scheme::Maven, "..."),
    ] {
        assert!(s.parse(bad).is_err(), "{s:?} {bad}");
    }
}

#[test]
fn ecosystem_lookup_ignores_case_and_release_suffix() {
    assert_eq!(Scheme::for_ecosystem("Debian:11"), Some(Scheme::Deb));
    assert_eq!(Scheme::for_ecosystem("Rocky Linux:9"), Some(Scheme::Rpm));
    assert_eq!(Scheme::for_ecosystem("alpine:v3.19"), Some(Scheme::Apk));
    assert_eq!(Scheme::for_ecosystem("Arch Linux"), None);
    assert_eq!(Scheme::for_ecosystem("PyPI"), Some(Scheme::Pep440));
    assert_eq!(Scheme::for_ecosystem("npm:foo"), Some(Scheme::Semver));
    assert_eq!(Scheme::for_ecosystem("crates.io"), Some(Scheme::Semver));
    assert_eq!(Scheme::for_ecosystem("Go"), Some(Scheme::Go));
}

#[test]
fn names_normalize_per_ecosystem() {
    assert_eq!(
        normalize_name("PyPI", "Foo_Bar.baz--Qux"),
        "foo-bar-baz-qux"
    );
    assert_eq!(normalize_name("npm", "@Scope/Pkg"), "@scope/pkg");
    assert_eq!(normalize_name("Maven", "org.foo:Bar"), "org.foo:Bar");
    assert_eq!(normalize_name("crates.io", "Serde_Json"), "serde-json");
}

/// Req 15.14 on a pool of awkward strings: reflexive, antisymmetric, transitive.
#[test]
fn comparers_are_total_orders_on_fixture_pool() {
    let pool: [(Scheme, &[&str]); 4] = [
        (
            Scheme::Maven,
            &[
                "1",
                "1.0",
                "1.0.0",
                "1-sp1",
                "1.0-sp1",
                "1.sp",
                "1-alpha",
                "1.0.alpha",
                "1.0.1",
                "2.0.0-preview",
                "2.0.1",
                "2.0",
                "1-1",
                "1.1",
                "1.0-ga-1",
                "1.0rc1",
                "1.0.0-rc1",
                "1.0-SNAPSHOT",
                "1_x",
                "1.0.jre",
                "1.0-0.1",
                "1.0.0.0.1",
            ],
        ),
        (
            Scheme::Pep440,
            &[
                "1.0.dev1",
                "1.0a1",
                "1.0",
                "1.0.post1",
                "1!0.5",
                "1.0+abc",
                "1.0a1.dev1",
                "0.9",
            ],
        ),
        (
            Scheme::RubyGems,
            &[
                "1",
                "1.0.a",
                "1.0.0.rc1",
                "3.0.pre",
                "3.0.0.beta4",
                "1.0.b1",
                "2",
            ],
        ),
        (
            Scheme::Semver,
            &[
                "1.0.0",
                "1.0.0-alpha",
                "1.0.0-alpha.1",
                "1.0.0-1",
                "1",
                "2.0.0-rc.1",
            ],
        ),
    ];
    for (s, list) in pool {
        for a in list {
            assert_eq!(cmp(s, a, a), Ordering::Equal);
            for b in list {
                assert_eq!(cmp(s, a, b), cmp(s, b, a).reverse(), "{a} vs {b}");
                for c in list {
                    if cmp(s, a, b) != Ordering::Greater && cmp(s, b, c) != Ordering::Greater {
                        assert_ne!(cmp(s, a, c), Ordering::Greater, "{a} <= {b} <= {c}");
                    }
                }
            }
        }
    }
}

#[test]
fn composer_normalizes_to_four_parts_and_orders_stability_words() {
    same(
        Scheme::Packagist,
        &["1.0", "1.0.0", "1.0.0.0", "v1.0.0", "1"],
    );
    same(Scheme::Packagist, &["1.0.0-RC1", "1.0.0rc1", "1.0.0-rc.1"]);
    same(
        Scheme::Packagist,
        &["1.0.0-p1", "1.0.0-pl1", "1.0.0-patch1"],
    );
    same(Scheme::Packagist, &["1.0.0-alpha2", "1.0.0-a2"]);
    ascending(
        Scheme::Packagist,
        &[
            "1.0.0-dev",
            "1.0.0-alpha1",
            "1.0.0-alpha2",
            "1.0.0-beta",
            "1.0.0-beta2",
            "1.0.0-RC1",
            "1.0.0",
            "1.0.0-p1",
            "1.0.0-p2",
            "1.0.0.1",
            "1.0.1",
            "1.10",
        ],
    );
}

#[test]
fn composer_rejects_branch_versions() {
    for v in [
        "dev-main",
        "dev-master",
        "1.x-dev",
        "2.0.x-dev",
        "",
        "beta",
        "1.0 0",
    ] {
        assert!(Scheme::Packagist.parse(v).is_err(), "{v}");
    }
}

#[test]
fn pub_orders_build_metadata_hex_ignores_it() {
    ascending(
        Scheme::Pub,
        &[
            "1.0.0-beta",
            "1.0.0-beta+1",
            "1.0.0",
            "1.0.0+1",
            "1.0.0+2",
            "1.0.0+10",
            "1.0.0+build",
            "1.0.1",
        ],
    );
    assert_eq!(Scheme::for_ecosystem("Pub"), Some(Scheme::Pub));
    assert_eq!(Scheme::for_ecosystem("Hex"), Some(Scheme::Semver));
    same(Scheme::Semver, &["1.0.0", "1.0.0+1", "1.0.0+build"]);
}

#[test]
fn debian_ordering() {
    ascending(
        Scheme::Deb,
        &[
            "1.0~~", "1.0~beta", "1.0~rc1", "1.0", "1.0-1", "1.0-1.1", "1.0-2", "1.0a", "1.0+dfsg",
            "1.0.1", "1.1", "1.10", "2:0.1",
        ],
    );
    // A missing epoch is 0 and a missing revision is `0`.
    same(Scheme::Deb, &["1.0", "0:1.0", "1.0-0", "1.00", "0:1.0-0"]);
    ascending(Scheme::Deb, &["9:1", "10:0.1"]);
    ascending(
        Scheme::Deb,
        &["3.0.11-1~deb12u1", "3.0.11-1~deb12u2", "3.0.11-1"],
    );
    // Colons are allowed after the epoch; the revision is after the last hyphen.
    same(Scheme::Deb, &["1:2:3-4-5", "1:2:3-4-5"]);
    ascending(Scheme::Deb, &["1:2-4-5", "1:2-4-6"]);
}

#[test]
fn rpm_ordering() {
    ascending(
        Scheme::Rpm,
        &[
            "1.0~rc1", "1.0", "1.0^git1", "1.0^git2", "1.0a", "1.0.1", "1.10", "1:0.1",
        ],
    );
    ascending(
        Scheme::Rpm,
        &["2.0-1.el9", "2.0-1.el9_2", "2.0-2.el9", "2.0-10.el9"],
    );
    // Separators are dropped, leading zeros do not count, a missing epoch is 0.
    same(Scheme::Rpm, &["1.0", "1_0", "1..0", "0:1.0", "01.0"]);
    // Unlike grype, `1.0` is below `1.0.0` (as `rpm` itself orders them), so equality
    // stays transitive.
    ascending(Scheme::Rpm, &["1.0", "1.0.0"]);
    // Numbers beat letters, and a longer letter run beats its prefix.
    ascending(Scheme::Rpm, &["1.a", "1.b", "1.ba", "1.1"]);
}

#[test]
fn apk_ordering() {
    ascending(
        Scheme::Apk,
        &[
            "1.0_alpha",
            "1.0_alpha2",
            "1.0_beta1",
            "1.0_pre",
            "1.0_rc1",
            "1.0",
            "1.0-r1",
            "1.0-r2",
            "1.0_p1",
            "1.0a",
            "1.0a_p1",
            "1.0.1",
            "1.01",
            "1.1",
            "2",
        ],
    );
    same(
        Scheme::Apk,
        &["1.0", "1", "1.00", "v1.0", "1.0-r0", "1.0-r", "1.0~abc123"],
    );
    same(Scheme::Apk, &["1-r1", "1-r01"]);
    // `1.01` is the fraction 0.01: below `1.1`, equal to `1.010`.
    ascending(Scheme::Apk, &["1.01", "1.02", "1.1"]);
    same(Scheme::Apk, &["1.01", "1.010"]);
    ascending(Scheme::Apk, &["0.9.8", "0.9.8a", "0.9.8b", "0.9.9"]);
}

#[test]
fn os_versions_reject_garbage() {
    for (s, bad) in [
        (Scheme::Deb, ""),
        (Scheme::Deb, "a:1"),
        (Scheme::Deb, "1.0-"),
        (Scheme::Deb, "1.0 2"),
        (Scheme::Deb, "1.0-é"),
        (Scheme::Rpm, ""),
        (Scheme::Rpm, "x:1.0"),
        (Scheme::Rpm, "--"),
        (Scheme::Rpm, "1 0"),
        (Scheme::Apk, ""),
        (Scheme::Apk, "abc"),
        (Scheme::Apk, "1.0_foo"),
        (Scheme::Apk, "1.0-x"),
        (Scheme::Apk, "1..0"),
        (Scheme::Apk, "1."),
        (Scheme::Apk, "1.0~"),
    ] {
        assert!(s.parse(bad).is_err(), "{s:?} {bad:?}");
    }
}

/// Req 15.14 for the OS schemes on a pool of awkward strings.
#[test]
fn os_comparers_are_total_orders_on_fixture_pool() {
    let pool: [(Scheme, &[&str]); 3] = [
        (
            Scheme::Deb,
            &[
                "1", "1.0", "1.00", "0:1", "1~", "1~~", "1a", "1+", "1-0", "1-1", "1-1~", "1:0",
                "2:1-1", "1.0.0", "10", "9", "a", "~", "1.0-1+b1",
            ],
        ),
        (
            Scheme::Rpm,
            &[
                "1", "1.0", "1.0.0", "01", "1~", "1^", "1^a", "1a", "1-1", "1-1.el9", "0:1", "1:0",
                "a", "~", "1_0", "9", "10",
            ],
        ),
        (
            Scheme::Apk,
            &[
                "1", "1.0", "1.0.0", "1.01", "1.010", "1.1", "1a", "1_p", "1_rc", "1_rc1", "1-r1",
                "1_p1-r2", "1.0.1", "0", "0.1", "10", "9",
            ],
        ),
    ];
    for (s, list) in pool {
        for a in list {
            assert_eq!(cmp(s, a, a), Ordering::Equal);
            for b in list {
                assert_eq!(cmp(s, a, b), cmp(s, b, a).reverse(), "{a} vs {b}");
                let (pa, pb) = (s.parse(a).unwrap(), s.parse(b).unwrap());
                // Equal under the order means equal as values.
                assert_eq!(pa == pb, pa.cmp(&pb) == Ordering::Equal, "{a} vs {b}");
                for c in list {
                    if cmp(s, a, b) != Ordering::Greater && cmp(s, b, c) != Ordering::Greater {
                        assert_ne!(cmp(s, a, c), Ordering::Greater, "{a} <= {b} <= {c}");
                    }
                }
            }
        }
    }
}
