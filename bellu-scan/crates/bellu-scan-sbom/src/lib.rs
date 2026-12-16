//! `bellu-scan-sbom`: lockfile, manifest and binary parsers, purl builder and
//! dependency graph for bellu-scan (Requirements 11 to 13).
//!
//! [`parse_file`] turns one package file into [`Parsed`]: packages with purl,
//! optional CPE, relationship and tags, plus dependency edges between their
//! purls. [`SbomEngine`] runs it over the Walker's files and hands packages
//! and edges to the Core as artifacts. The reference study is
//! `~/scanner-ref/notes/sbom.md`.
mod actions;
mod beam;
mod binary;
mod bun;
mod cargo;
mod clojure;
mod conda;
mod cpe;
mod cpp;
mod dart;
mod detect;
mod dotnet;
mod engine;
mod files;
mod golang;
mod haskell;
mod hf;
mod import;
mod import_cdx;
mod import_engine;
mod import_spdx;
mod java;
mod julia;
mod lua;
mod model;
mod models;
mod nim;
mod npm;
mod ocaml;
mod os;
mod perl;
mod php;
mod pnpm;
mod purl;
mod python;
mod rlang;
mod ruby;
mod swift;
mod terraform;
mod util;
mod xml;
mod yarn;
mod zig;
mod zip;

pub use cpe::cpe_for;
pub use detect::{Format, detect};
pub use engine::{ENGINE_VERSION, RULE_ID, SbomEngine, WARN_PARSE, package_finding};
pub use files::{FileDigest, Unhashed, add_to_cyclonedx, add_to_spdx, hash_files};
pub use import::{
    ImportError, Imported, MAX_COMPONENTS, MAX_DEPTH, MAX_SBOM_BYTES, TAG_IMPORTED, WARN_IMPORT,
    import_bytes, import_file, source_label,
};
pub use import_engine::SbomImportEngine;
pub use model::{ParseCtx, Parsed};
pub use os::catalog_root;
pub use purl::{Purl, PurlError};

/// Parses one package file. Returns `None` when `path` is not a package file
/// for any supported format. A zero-byte file gives an empty result with no
/// error (Req 11.9).
pub fn parse_file(format: Format, content: &[u8], ctx: &ParseCtx<'_>) -> Parsed {
    if content.is_empty() {
        return Parsed::default();
    }
    let b = match format {
        Format::NpmLock => npm::parse_lock(content, ctx),
        Format::PackageJson => npm::parse_package_json(content, ctx),
        Format::PnpmLock => pnpm::parse_lock(content, ctx),
        Format::YarnLock => yarn::parse_lock(content, ctx),
        Format::BunLock => bun::parse_lock(content, ctx),
        Format::Requirements => python::parse_requirements(content, ctx),
        Format::PoetryLock => python::parse_poetry_lock(content, ctx),
        Format::PipfileLock => python::parse_pipfile_lock(content, ctx),
        Format::UvLock => python::parse_uv_lock(content, ctx),
        Format::SetupPy => python::parse_setup_py(content, ctx),
        Format::Pyproject => python::parse_pyproject(content, ctx),
        Format::PyMetadata => python::parse_metadata(content, ctx),
        Format::Wheel => python::parse_wheel(content, ctx),
        Format::GoMod => golang::parse_go_mod(content, ctx),
        Format::GoSum => golang::parse_go_sum(content, ctx),
        Format::CargoLock => cargo::parse_lock(content, ctx),
        Format::Pom => java::parse_pom(content, ctx),
        Format::GradleLock => java::parse_gradle_lock(content, ctx),
        Format::Jar => java::parse_jar(content, ctx),
        Format::ComposerLock => php::parse_lock(content, ctx),
        Format::GemfileLock => ruby::parse_lock(content, ctx),
        Format::PackagesLockJson => dotnet::parse_packages_lock(content, ctx),
        Format::DepsJson => dotnet::parse_deps_json(content, ctx),
        Format::Csproj => dotnet::parse_csproj(content, ctx),
        Format::PackagesConfig => dotnet::parse_packages_config(content, ctx),
        Format::PubspecLock => dart::parse_lock(content, ctx),
        Format::SwiftResolved => swift::parse_resolved(content, ctx),
        Format::PodfileLock => swift::parse_podfile_lock(content, ctx),
        Format::MixLock => beam::parse_mix_lock(content, ctx),
        Format::RebarLock => beam::parse_rebar_lock(content, ctx),
        Format::StackLock => haskell::parse_stack_lock(content, ctx),
        Format::CabalFreeze => haskell::parse_cabal_freeze(content, ctx),
        Format::RenvLock => rlang::parse_lock(content, ctx),
        Format::CondaMeta => conda::parse_meta(content, ctx),
        Format::CondaEnv => conda::parse_environment(content, ctx),
        Format::ConanLock => cpp::parse_conan_lock(content, ctx),
        Format::Vcpkg => cpp::parse_vcpkg(content, ctx),
        Format::GithubActions => actions::parse_uses(content, ctx),
        Format::TerraformLock => terraform::parse_lock_hcl(content, ctx),
        Format::Terraform => terraform::parse_tf(content, ctx),
        Format::ModelGguf => models::parse_model(models::Kind::Gguf, content, ctx),
        Format::ModelSafetensors => models::parse_model(models::Kind::Safetensors, content, ctx),
        Format::ModelOnnx => models::parse_model(models::Kind::Onnx, content, ctx),
        Format::HfRefs => hf::parse_refs(content, ctx),
        Format::Rockspec => lua::parse_rockspec(content, ctx),
        Format::LuarocksLock => lua::parse_lock(content, ctx),
        Format::Cpanfile => perl::parse_cpanfile(content, ctx),
        Format::CpanSnapshot => perl::parse_snapshot(content, ctx),
        Format::PerlMeta => perl::parse_meta(content, ctx),
        Format::Opam => ocaml::parse_opam(content, ctx),
        Format::OpamInstalled => ocaml::parse_installed(content, ctx),
        Format::JuliaManifest => julia::parse_manifest(content, ctx),
        Format::JuliaProject => julia::parse_project(content, ctx),
        Format::ZigZon => zig::parse_zon(content, ctx),
        Format::Nimble => nim::parse_nimble(content, ctx),
        Format::NimbleLock => nim::parse_lock(content, ctx),
        Format::NimInstalled => nim::parse_installed(content, ctx),
        Format::ProjectClj => clojure::parse_project_clj(content, ctx),
        Format::DepsEdn => clojure::parse_deps_edn(content, ctx),
        Format::Dpkg => os::parse_dpkg(content, ctx),
        Format::Apk => os::parse_apk(content, ctx),
        Format::RpmSqlite => os::parse_rpm_sqlite(content, ctx),
        Format::RpmBdb => os::parse_rpm_bdb(content, ctx),
        Format::RpmNdb => os::parse_rpm_ndb(content, ctx),
        Format::Pacman => os::parse_pacman(content, ctx),
        Format::Portage => os::parse_portage(content, ctx),
        Format::NixDb => os::parse_nix(content, ctx),
        Format::Brew => os::parse_brew(content, ctx),
        Format::Snap => os::parse_snap(content, ctx),
        Format::Flatpak => os::parse_flatpak(content, ctx),
        Format::WingetDb => os::parse_winget(content, ctx),
        Format::Binary => {
            let mut b = binary::parse_go_binary(content, ctx);
            b.absorb(binary::parse_rust_binary(content, ctx));
            b
        }
    };
    b.finish(ctx.path)
}
