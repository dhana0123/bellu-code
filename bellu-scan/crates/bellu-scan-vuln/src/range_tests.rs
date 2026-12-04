//! Range-walk fixtures from the "OSV events" and "Records" edge cases in vuln.md.

use crate::osv::Advisory;
use crate::range::{MatchError, PackageRef, match_advisory};

fn adv(json: &str) -> Advisory {
    serde_json::from_str(json).expect("fixture json")
}

fn run(eco: &str, name: &str, ver: &str, a: &Advisory) -> (bool, Option<String>, usize) {
    let r = match_advisory(
        &PackageRef {
            ecosystem: eco,
            name,
            version: ver,
        },
        a,
    )
    .expect("match");
    (r.affected, r.fixed, r.warnings.len())
}

fn npm(events: &str) -> Advisory {
    adv(&format!(
        r#"{{"id":"X-1","affected":[{{"package":{{"ecosystem":"npm","name":"p"}},
        "ranges":[{{"type":"SEMVER","events":{events}}}]}}]}}"#
    ))
}

#[test]
fn introduced_fixed_boundaries() {
    let a = npm(r#"[{"introduced":"1.0.0"},{"fixed":"1.2.0"}]"#);
    assert_eq!(run("npm", "p", "0.9.0", &a), (false, None, 0));
    assert_eq!(
        run("npm", "p", "1.0.0", &a),
        (true, Some("1.2.0".into()), 0)
    );
    assert_eq!(
        run("npm", "p", "1.1.9", &a),
        (true, Some("1.2.0".into()), 0)
    );
    // `fixed` is exclusive.
    assert_eq!(run("npm", "p", "1.2.0", &a), (false, None, 0));
}

#[test]
fn open_ended_range_has_no_fix() {
    let a = npm(r#"[{"introduced":"0"}]"#);
    assert_eq!(run("npm", "p", "99.0.0", &a), (true, None, 0));
}

#[test]
fn last_affected_is_inclusive() {
    let a = npm(r#"[{"introduced":"0"},{"last_affected":"2.0.0"}]"#);
    assert_eq!(run("npm", "p", "2.0.0", &a), (true, None, 0));
    assert_eq!(run("npm", "p", "2.0.1", &a), (false, None, 0));
}

#[test]
fn events_are_sorted_not_read_in_file_order() {
    let a = npm(r#"[{"fixed":"1.2.0"},{"introduced":"1.0.0"}]"#);
    assert_eq!(
        run("npm", "p", "1.1.0", &a),
        (true, Some("1.2.0".into()), 0)
    );
    assert_eq!(run("npm", "p", "1.3.0", &a), (false, None, 0));
}

#[test]
fn backport_branches_pick_lowest_fix_above_installed() {
    let a = adv(
        r#"{"id":"X-2","affected":[{"package":{"ecosystem":"npm","name":"p"},
        "ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.5.0"}]},
                  {"type":"SEMVER","events":[{"introduced":"2.0.0"},{"fixed":"2.3.0"}]},
                  {"type":"SEMVER","events":[{"introduced":"3.0.0"},{"fixed":"3.1.0"}]}]}]}"#,
    );
    assert_eq!(
        run("npm", "p", "1.0.0", &a),
        (true, Some("1.5.0".into()), 0)
    );
    assert_eq!(
        run("npm", "p", "2.1.0", &a),
        (true, Some("2.3.0".into()), 0)
    );
    assert_eq!(run("npm", "p", "1.7.0", &a), (false, None, 0));
}

#[test]
fn fixed_is_lowest_above_installed_not_first_event() {
    // Two ranges in file order 2.3.0 then 1.5.0; both contain installed 1.0.0 via the first.
    let a = adv(
        r#"{"id":"X-3","affected":[{"package":{"ecosystem":"npm","name":"p"},
        "ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"2.3.0"}]},
                  {"type":"SEMVER","events":[{"introduced":"0.5.0"},{"fixed":"1.5.0"}]}]}]}"#,
    );
    assert_eq!(
        run("npm", "p", "1.0.0", &a),
        (true, Some("1.5.0".into()), 0)
    );
}

#[test]
fn introduced_after_fixed_in_file_order() {
    let a = npm(r#"[{"introduced":"3.0.0"},{"fixed":"1.0.0"}]"#);
    // Sorted: fixed 1.0.0, then introduced 3.0.0 (open-ended).
    assert_eq!(run("npm", "p", "0.5.0", &a), (false, None, 0));
    assert_eq!(run("npm", "p", "3.5.0", &a), (true, None, 0));
}

#[test]
fn limit_caps_the_range() {
    let a = npm(r#"[{"introduced":"1.0.0"},{"limit":"2.0.0"}]"#);
    assert_eq!(run("npm", "p", "1.5.0", &a), (true, None, 0));
    assert_eq!(run("npm", "p", "2.0.0", &a), (false, None, 0));
}

#[test]
fn explicit_versions_without_ranges() {
    let a = adv(
        r#"{"id":"X-4","affected":[{"package":{"ecosystem":"PyPI","name":"Django"},
        "versions":["3.2","3.2.1"]}]}"#,
    );
    assert_eq!(run("PyPI", "django", "3.2.0", &a), (true, None, 0));
    assert_eq!(run("PyPI", "django", "3.2.2", &a), (false, None, 0));
}

#[test]
fn git_ranges_are_ignored() {
    let a = adv(
        r#"{"id":"X-5","affected":[{"package":{"ecosystem":"npm","name":"p"},
        "ranges":[{"type":"GIT","events":[{"introduced":"0"}]}]}]}"#,
    );
    assert_eq!(run("npm", "p", "1.0.0", &a), (false, None, 0));
}

#[test]
fn semver_range_in_non_semver_ecosystem_uses_semver() {
    // Maven comparer would read 1.0.0-rc.1 differently; the SEMVER range type wins.
    let a = adv(
        r#"{"id":"X-6","affected":[{"package":{"ecosystem":"Maven","name":"g:a"},
        "ranges":[{"type":"SEMVER","events":[{"introduced":"1.0.0"},{"fixed":"1.1.0"}]}]}]}"#,
    );
    let (hit, fixed, w) = run("Maven", "g:a", "1.0.5", &a);
    assert!(hit && w == 0, "hit={hit} warnings={w}");
    // Fixed bounds from a foreign scheme are not offered as a fix version.
    assert_eq!(fixed, None);
}

#[test]
fn unparseable_bound_skips_range_with_warning_and_is_never_silent() {
    let a = adv(
        r#"{"id":"X-7","affected":[{"package":{"ecosystem":"npm","name":"p"},
        "ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"not-a-version"}]},
                  {"type":"SEMVER","events":[{"introduced":"5.0.0"}]}]}]}"#,
    );
    let r = match_advisory(
        &PackageRef {
            ecosystem: "npm",
            name: "p",
            version: "1.0.0",
        },
        &a,
    )
    .unwrap();
    assert!(!r.affected);
    assert_eq!(r.warnings.len(), 1);
    assert_eq!(r.warnings[0].advisory_id, "X-7");
    assert_eq!(r.warnings[0].package, "p");
    assert_eq!(r.warnings[0].bound, "not-a-version");
    // The second range still applies.
    assert_eq!(run("npm", "p", "6.0.0", &a), (true, None, 1));
}

#[test]
fn unsupported_ecosystem_is_an_error_not_a_miss() {
    let a = adv(r#"{"id":"X-8"}"#);
    let e = match_advisory(
        &PackageRef {
            ecosystem: "Arch Linux",
            name: "p",
            version: "1",
        },
        &a,
    )
    .unwrap_err();
    assert!(matches!(e, MatchError::UnsupportedEcosystem(_)));
}

#[test]
fn unparseable_installed_version_is_an_error() {
    let a = npm(r#"[{"introduced":"0"}]"#);
    let e = match_advisory(
        &PackageRef {
            ecosystem: "npm",
            name: "p",
            version: "latest",
        },
        &a,
    )
    .unwrap_err();
    assert!(matches!(e, MatchError::UnparseableVersion { .. }));
}

#[test]
fn record_naming_two_packages_matches_only_ours() {
    let a = adv(r#"{"id":"X-9","affected":[
        {"package":{"ecosystem":"npm","name":"other"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"}]}]},
        {"package":{"ecosystem":"PyPI","name":"p"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"}]}]},
        {"package":{"ecosystem":"npm","name":"p"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"2.0.0"}]}]}]}"#);
    assert_eq!(
        run("npm", "p", "1.0.0", &a),
        (true, Some("2.0.0".into()), 0)
    );
    assert_eq!(run("npm", "q", "1.0.0", &a), (false, None, 0));
}

#[test]
fn ecosystem_release_suffix_and_name_normalization() {
    let a = adv(
        r#"{"id":"X-10","affected":[{"package":{"ecosystem":"PyPI:3.11","name":"Foo_Bar"},
        "ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1.0"}]}]}]}"#,
    );
    assert_eq!(
        run("pypi", "foo.bar", "0.9", &a),
        (true, Some("1.0".into()), 0)
    );
}

#[test]
fn withdrawn_and_empty_affected_yield_nothing() {
    let w = adv(
        r#"{"id":"X-11","withdrawn":"2024-01-01T00:00:00Z","affected":[{"package":{"ecosystem":"npm","name":"p"},
        "ranges":[{"type":"SEMVER","events":[{"introduced":"0"}]}]}]}"#,
    );
    assert_eq!(run("npm", "p", "1.0.0", &w), (false, None, 0));
    assert_eq!(
        run("npm", "p", "1.0.0", &adv(r#"{"id":"X-12"}"#)),
        (false, None, 0)
    );
}

#[test]
fn go_pseudo_version_and_incompatible() {
    let a = adv(
        r#"{"id":"X-13","affected":[{"package":{"ecosystem":"Go","name":"example.com/m"},
        "ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.2.3"}]}]}]}"#,
    );
    assert_eq!(
        run("Go", "example.com/m", "v1.2.2+incompatible", &a),
        (true, Some("1.2.3".into()), 0)
    );
    assert_eq!(
        run(
            "Go",
            "example.com/m",
            "v0.0.0-20200101000000-abcdef123456",
            &a
        ),
        (true, Some("1.2.3".into()), 0)
    );
    assert_eq!(run("Go", "example.com/m", "v1.2.3", &a), (false, None, 0));
}

#[test]
fn pypi_local_version_against_bound_without_local() {
    let a = adv(
        r#"{"id":"X-14","affected":[{"package":{"ecosystem":"PyPI","name":"p"},
        "ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1.0"}]}]}]}"#,
    );
    // 1.0+abc is the fixed release with a local tag: not affected.
    assert_eq!(run("PyPI", "p", "1.0+abc", &a), (false, None, 0));
    assert_eq!(
        run("PyPI", "p", "1.0rc1+abc", &a),
        (true, Some("1.0".into()), 0)
    );
}

#[test]
fn maven_runtime_suffix_in_installed_version() {
    let a = adv(
        r#"{"id":"X-15","affected":[{"package":{"ecosystem":"Maven","name":"g:a"},
        "ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"12.10.2"}]}]}]}"#,
    );
    assert_eq!(run("Maven", "g:a", "12.10.2.jre11", &a), (false, None, 0));
    assert_eq!(
        run("Maven", "g:a", "12.10.1.jre11", &a),
        (true, Some("12.10.2".into()), 0)
    );
}

fn os_adv(eco: &str, name: &str, events: &str) -> Advisory {
    adv(&format!(
        r#"{{"id":"DSA-1","affected":[{{"package":{{"ecosystem":"{eco}","name":"{name}"}},
        "ranges":[{{"type":"ECOSYSTEM","events":{events}}}]}}]}}"#
    ))
}

#[test]
fn debian_range_uses_dpkg_order_and_reports_the_fix() {
    let a = os_adv(
        "Debian:12",
        "openssl",
        r#"[{"introduced":"0"},{"fixed":"3.0.11-1~deb12u2"}]"#,
    );
    assert_eq!(
        run("Debian:12", "openssl", "3.0.11-1~deb12u1", &a),
        (true, Some("3.0.11-1~deb12u2".into()), 0)
    );
    assert_eq!(
        run("Debian:12", "openssl", "3.0.11-1~deb12u2", &a),
        (false, None, 0)
    );
    // The `~` sorts below the bare revision, so the plain `-1` build is newer.
    assert_eq!(
        run("Debian:12", "openssl", "3.0.11-1", &a),
        (false, None, 0)
    );
}

#[test]
fn os_advisories_of_another_release_do_not_match() {
    let a = os_adv("Debian:11", "openssl", r#"[{"introduced":"0"}]"#);
    assert_eq!(run("Debian:12", "openssl", "1.0", &a), (false, None, 0));
    assert_eq!(run("Debian:11", "openssl", "1.0", &a), (true, None, 0));
    // A package of unknown release (plain ecosystem) takes any release.
    assert_eq!(run("Debian", "openssl", "1.0", &a), (true, None, 0));
    let u = os_adv(
        "Ubuntu:22.04:LTS",
        "curl",
        r#"[{"introduced":"0"},{"fixed":"7.81.0-1ubuntu1.15"}]"#,
    );
    assert_eq!(
        run("Ubuntu:22.04", "curl", "7.81.0-1ubuntu1.14", &u),
        (true, Some("7.81.0-1ubuntu1.15".into()), 0)
    );
    assert_eq!(run("Ubuntu:20.04", "curl", "1.0", &u), (false, None, 0));
}

#[test]
fn alpine_and_rpm_ranges() {
    let a = os_adv(
        "Alpine:v3.19",
        "busybox",
        r#"[{"introduced":"0"},{"fixed":"1.36.1-r16"}]"#,
    );
    assert_eq!(
        run("Alpine:v3.19", "busybox", "1.36.1-r15", &a),
        (true, Some("1.36.1-r16".into()), 0)
    );
    assert_eq!(
        run("Alpine:v3.19", "busybox", "1.36.1-r16", &a),
        (false, None, 0)
    );
    assert_eq!(run("Alpine:v3.18", "busybox", "1.0", &a), (false, None, 0));
    let r = os_adv(
        "Red Hat:enterprise_linux:9::appstream",
        "bash",
        r#"[{"introduced":"0"},{"fixed":"5.1.8-6.el9_1"}]"#,
    );
    assert_eq!(
        run("Red Hat:9", "bash", "5.1.8-4.el9", &r),
        (true, Some("5.1.8-6.el9_1".into()), 0)
    );
    assert_eq!(
        run("Red Hat:9", "bash", "5.1.8-6.el9_1", &r),
        (false, None, 0)
    );
    assert_eq!(
        run("Red Hat:8", "bash", "5.1.8-4.el9", &r),
        (false, None, 0)
    );
}
