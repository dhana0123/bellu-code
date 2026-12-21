//! Where an image comes from when it is not a file: a registry or the local
//! container daemon (Requirement 27.2 to 27.5), and the base-image update
//! lookup (Requirement 27.8). Task 21.48.
//!
//! The fetched archive lives in a private scratch directory that is removed
//! when this function returns, after it was unpacked. Credentials are read
//! here and handed to the registry client; nothing here prints them.
use std::path::PathBuf;
use std::time::Duration;

use bellu_scan_config::Settings;
use bellu_scan_core::ExitCode;
use bellu_scan_core::image::base::{self, BaseImage};
#[cfg(unix)]
use bellu_scan_core::image::daemon;
use bellu_scan_core::image::{
    FetchDir, ImageLimits, Reference, Unpacked, WARN_BASE_IMAGE_UNKNOWN, unpack_image,
};
use bellu_scan_finding::{Finding, Warning};
use bellu_scan_vuln::registry::{
    self, BlobKind, ConfigLookup, Credentials, Platform, RegistryError, RegistryOptions,
};

use crate::Env;
use crate::cli::ScanArgs;

/// Longest wait for a daemon export.
const DAEMON_TIMEOUT: Duration = Duration::from_secs(15 * 60);

/// A failure with the exit code it maps to.
pub type Failure = (String, ExitCode);

/// Where the image comes from.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Source {
    Registry,
    Daemon,
}

impl Source {
    pub fn parse(s: &str) -> Option<Source> {
        match s {
            "registry" => Some(Source::Registry),
            "daemon" => Some(Source::Daemon),
            _ => None,
        }
    }
}

fn docker_config_dir(env: &Env) -> Option<PathBuf> {
    env.var("DOCKER_CONFIG")
        .filter(|d| !d.is_empty())
        .map(PathBuf::from)
        .or_else(|| env.home.as_ref().map(|h| h.join(".docker")))
}

/// Credentials for `registry`: the environment first (only for the registry of
/// the image named on the command line), then the Docker config. A warning
/// is returned when the config can only name a credential helper.
fn credentials(
    env: &Env,
    registry: &str,
    allow_env: bool,
    warnings: &mut Vec<Warning>,
) -> Option<Credentials> {
    if allow_env && let Some(c) = registry::from_env(|k| env.var(k)) {
        return Some(c);
    }
    let dir = docker_config_dir(env)?;
    match registry::from_docker_config(&dir, registry) {
        ConfigLookup::Found(c) => Some(c),
        ConfigLookup::Missing => None,
        ConfigLookup::HelperNotSupported => {
            warnings.push(Warning::new(
                "registry_credentials",
                format!(
                    "the Docker config names a credential helper for {registry}; helpers are not run, so no credentials are used"
                ),
            ));
            None
        }
        ConfigLookup::Unusable(m) => {
            warnings.push(Warning::new("registry_credentials", m));
            None
        }
    }
}

/// Fetches the image named by `--image` and unpacks it.
pub fn fetch_and_unpack(
    args: &ScanArgs,
    name: &str,
    settings: &Settings,
    env: &Env,
    warnings: &mut Vec<Warning>,
) -> Result<Unpacked, Failure> {
    let source =
        Source::parse(args.image_source.as_deref().unwrap_or("registry")).ok_or_else(|| {
            (
                "--image-source must be registry or daemon".to_owned(),
                ExitCode::Usage,
            )
        })?;
    let limits = ImageLimits::default();
    let dir = FetchDir::create().map_err(|e| {
        (
            format!("cannot create a scratch directory: {e}"),
            ExitCode::Internal,
        )
    })?;
    let archive = dir.path().join("image.tar");
    match source {
        Source::Daemon => {
            if args.platform.is_some() {
                return Err((
                    "--platform applies to registry images; the daemon exports the image it has"
                        .to_owned(),
                    ExitCode::Usage,
                ));
            }
            #[cfg(unix)]
            {
                let socket = daemon::socket_path(env.var("DOCKER_HOST").as_deref())
                    .map_err(|e| (e.to_string(), ExitCode::Internal))?;
                daemon::export_image(
                    &socket,
                    name,
                    &archive,
                    limits.max_total_bytes,
                    DAEMON_TIMEOUT,
                )
                .map_err(|e| {
                    (
                        format!("cannot export image `{name}` from the container daemon: {e}"),
                        ExitCode::Internal,
                    )
                })?;
            }
            #[cfg(not(unix))]
            {
                let _ = (env, &archive, DAEMON_TIMEOUT);
                return Err((
                    "exporting from the container daemon needs a Unix host".to_owned(),
                    ExitCode::Internal,
                ));
            }
        }
        Source::Registry => {
            let reference = Reference::parse(name)
                .map_err(|m| (format!("invalid image reference: {m}"), ExitCode::Usage))?;
            let platform = match &args.platform {
                Some(p) => Platform::parse(p).map_err(|m| (m, ExitCode::Usage))?,
                None => Platform::host(),
            };
            let mut opts = RegistryOptions::new();
            opts.offline = settings.offline;
            opts.platform = platform;
            opts.insecure = args.insecure_registry.clone();
            opts.proxy_unix = settings.proxy_unix.clone();
            opts.max_bytes = limits.max_total_bytes;
            opts.max_layers = limits.max_layers;
            opts.credentials = credentials(env, &reference.registry, true, warnings);
            registry::pull(&reference, &opts, &archive).map_err(|e| {
                let code = match &e {
                    RegistryError::Digest {
                        kind: BlobKind::Layer,
                        ..
                    } => ExitCode::Usage,
                    _ => ExitCode::Internal,
                };
                // A layer whose bytes do not match its digest is a corrupt layer
                // (Req 27.10); every other failure is a failed pull (Req 27.3).
                match code {
                    ExitCode::Usage => (e.to_string(), code),
                    _ => (format!("cannot pull image `{name}`: {e}"), code),
                }
            })?;
        }
    }
    unpack_image(&archive, &limits).map_err(|e| (e.to_string(), e.exit_code()))
}

/// The result of the base-image check.
pub enum BaseCheck {
    /// A newer tag is known.
    Newer(Box<Finding>),
    /// The base image is known and nothing newer of the same form is listed.
    UpToDate,
    /// The base image is known; a newer tag could not be determined.
    Unknown(Warning),
}

fn unknown(base: &BaseImage, why: &str) -> BaseCheck {
    BaseCheck::Unknown(Warning::new(
        WARN_BASE_IMAGE_UNKNOWN,
        format!(
            "the image declares {} as its base image; whether a newer tag exists is unknown: {why}",
            base.reference
        ),
    ))
}

/// Looks the base image up (Requirement 27.8). See
/// `bellu_scan_core::image::base` for what is read and what is claimed.
pub fn check_base(base: &BaseImage, settings: &Settings, env: &Env) -> BaseCheck {
    check_base_with(base, settings, &|r| {
        let mut warnings = Vec::new();
        let mut opts = RegistryOptions::new();
        opts.proxy_unix = settings.proxy_unix.clone();
        opts.timeout = Duration::from_secs(30);
        opts.credentials = credentials(env, &r.registry, false, &mut warnings);
        registry::list_tags(r, &opts).map_err(|e| e.to_string())
    })
}

/// [`check_base`] with the tag listing supplied (tests pass a fake).
pub fn check_base_with(
    base: &BaseImage,
    settings: &Settings,
    list: &dyn Fn(&Reference) -> Result<Vec<String>, String>,
) -> BaseCheck {
    let r = &base.reference;
    let Some(tag) = r.tag.as_deref() else {
        return unknown(base, "the base image is named by digest, without a tag");
    };
    if !base::tag_has_order(tag) {
        return unknown(
            base,
            &format!("the tag `{tag}` has no version number to compare"),
        );
    }
    if settings.offline {
        return unknown(base, "offline, the registry was not asked");
    }
    if !base::lookup_allowed(r) {
        return unknown(
            base,
            "only public registries on https port 443 are asked about the base image of an image",
        );
    }
    match list(r) {
        Err(e) => unknown(base, &format!("the tag lookup failed: {e}")),
        Ok(tags) => match base::newer_tag(tag, &tags) {
            None => BaseCheck::UpToDate,
            Some(newer) => match base::base_update_finding(base, newer) {
                Some(f) => BaseCheck::Newer(Box::new(f)),
                None => unknown(base, "the finding could not be built"),
            },
        },
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn base(name: &str) -> BaseImage {
        let cfg = serde_json::json!({"config": {"Labels": {base::LABEL_BASE_NAME: name}}});
        base::base_from_config(&cfg).unwrap()
    }

    fn tags(v: &[&str]) -> Result<Vec<String>, String> {
        Ok(v.iter().map(|s| (*s).to_owned()).collect())
    }

    fn online() -> Settings {
        Settings::defaults(None)
    }

    #[test]
    fn a_newer_tag_makes_an_info_finding_and_nothing_else_does() {
        let b = base("debian:12-slim");
        match check_base_with(&b, &online(), &|_| tags(&["12-slim", "13-slim", "latest"])) {
            BaseCheck::Newer(f) => {
                assert_eq!(f.severity(), bellu_scan_finding::Severity::Info);
                assert!(f.title().contains("13-slim"), "{}", f.title());
            }
            _ => panic!("expected a finding"),
        }
        assert!(matches!(
            check_base_with(&b, &online(), &|_| tags(&["11-slim", "12-slim"])),
            BaseCheck::UpToDate
        ));
    }

    #[test]
    fn what_cannot_be_shown_is_unknown_with_the_reason() {
        let reason = |c: BaseCheck| match c {
            BaseCheck::Unknown(w) => {
                assert_eq!(w.code, WARN_BASE_IMAGE_UNKNOWN);
                w.message
            }
            _ => panic!("expected unknown"),
        };
        let never = |_: &Reference| -> Result<Vec<String>, String> { panic!("no lookup expected") };
        let mut off = online();
        off.offline = true;
        assert!(reason(check_base_with(&base("debian:12-slim"), &off, &never)).contains("offline"));
        assert!(
            reason(check_base_with(&base("debian:latest"), &online(), &never))
                .contains("no version number")
        );
        assert!(
            reason(check_base_with(
                &base("localhost:5000/x:12"),
                &online(),
                &never
            ))
            .contains("public registries")
        );
        let digest = format!("debian@sha256:{}", "a".repeat(64));
        assert!(reason(check_base_with(&base(&digest), &online(), &never)).contains("digest"));
        let failed = check_base_with(&base("debian:12"), &online(), &|_| {
            Err("HTTP 500".to_owned())
        });
        assert!(reason(failed).contains("HTTP 500"));
    }
}
