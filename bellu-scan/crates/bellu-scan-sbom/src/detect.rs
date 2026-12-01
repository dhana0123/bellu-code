//! Which parser handles which file (Req 11.1 to 11.6).
use crate::util::base_of;

/// A supported package file format.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Format {
    NpmLock,
    PackageJson,
    PnpmLock,
    YarnLock,
    BunLock,
    Requirements,
    PoetryLock,
    PipfileLock,
    UvLock,
    SetupPy,
    Pyproject,
    PyMetadata,
    Wheel,
    GoMod,
    GoSum,
    CargoLock,
    Pom,
    GradleLock,
    Jar,
    ComposerLock,
    GemfileLock,
    PackagesLockJson,
    DepsJson,
    Csproj,
    PackagesConfig,
    PubspecLock,
    SwiftResolved,
    PodfileLock,
    MixLock,
    RebarLock,
    StackLock,
    CabalFreeze,
    RenvLock,
    CondaMeta,
    CondaEnv,
    ConanLock,
    Vcpkg,
    /// GitHub Actions workflow or composite action (`uses:`).
    GithubActions,
    TerraformLock,
    Terraform,
    ModelGguf,
    ModelSafetensors,
    ModelOnnx,
    /// Source or config file that may name Hugging Face models.
    HfRefs,
    /// A Go or Rust executable (build information).
    Binary,
}

impl Format {
    /// Formats that are archives or executables, passed as binary files.
    pub fn is_binary(self) -> bool {
        matches!(
            self,
            Format::Wheel
                | Format::Jar
                | Format::Binary
                | Format::ModelGguf
                | Format::ModelSafetensors
                | Format::ModelOnnx
        )
    }
}

/// The format of the file at `path` (Target-relative, `/` separated).
/// `binary` is the Walker's NUL-in-first-8-KiB flag; it only matters for
/// files whose name names no format.
///
/// Files below `node_modules` are ignored: the installed copies are not the
/// project's own lockfiles.
pub fn detect(path: &str, binary: bool) -> Option<Format> {
    if path.split('/').any(|s| s == "node_modules") {
        return None;
    }
    let base = base_of(path);
    let lower = base.to_ascii_lowercase();
    let dir = path.rsplit_once('/').map_or("", |(d, _)| d);
    let parent = base_of(dir);
    let by_name = match base {
        "package-lock.json" | "npm-shrinkwrap.json" => Some(Format::NpmLock),
        "package.json" => Some(Format::PackageJson),
        "pnpm-lock.yaml" => Some(Format::PnpmLock),
        "yarn.lock" => Some(Format::YarnLock),
        "bun.lock" => Some(Format::BunLock),
        "poetry.lock" => Some(Format::PoetryLock),
        "Pipfile.lock" => Some(Format::PipfileLock),
        "uv.lock" => Some(Format::UvLock),
        "setup.py" => Some(Format::SetupPy),
        "pyproject.toml" => Some(Format::Pyproject),
        "go.mod" => Some(Format::GoMod),
        "go.sum" => Some(Format::GoSum),
        "Cargo.lock" => Some(Format::CargoLock),
        "pom.xml" => Some(Format::Pom),
        "gradle.lockfile" => Some(Format::GradleLock),
        "composer.lock" => Some(Format::ComposerLock),
        "Gemfile.lock" => Some(Format::GemfileLock),
        "packages.lock.json" => Some(Format::PackagesLockJson),
        "packages.config" => Some(Format::PackagesConfig),
        "pubspec.lock" => Some(Format::PubspecLock),
        "Package.resolved" | ".package.resolved" => Some(Format::SwiftResolved),
        "Podfile.lock" => Some(Format::PodfileLock),
        "mix.lock" => Some(Format::MixLock),
        "rebar.lock" => Some(Format::RebarLock),
        "stack.yaml.lock" => Some(Format::StackLock),
        "cabal.project.freeze" => Some(Format::CabalFreeze),
        "renv.lock" => Some(Format::RenvLock),
        "environment.yml" | "environment.yaml" => Some(Format::CondaEnv),
        "conan.lock" => Some(Format::ConanLock),
        "vcpkg.json" => Some(Format::Vcpkg),
        ".terraform.lock.hcl" => Some(Format::TerraformLock),
        "action.yml" | "action.yaml" => Some(Format::GithubActions),
        "METADATA" if parent.ends_with(".dist-info") => Some(Format::PyMetadata),
        "PKG-INFO" if parent.ends_with(".egg-info") => Some(Format::PyMetadata),
        _ => None,
    };
    if by_name.is_some() {
        return by_name;
    }
    let in_dir = |d: &str| path.split('/').any(|s| s == d);
    if (lower.ends_with(".yml") || lower.ends_with(".yaml"))
        && path.contains(".github/workflows/")
        && (path.starts_with(".github/workflows/") || path.contains("/.github/workflows/"))
    {
        return Some(Format::GithubActions);
    }
    if lower.ends_with(".json") && parent == "conda-meta" {
        return Some(Format::CondaMeta);
    }
    if lower.ends_with(".tf") && !in_dir(".terraform") {
        return Some(Format::Terraform);
    }
    if lower.ends_with(".gguf") {
        return Some(Format::ModelGguf);
    }
    if lower.ends_with(".safetensors") {
        return Some(Format::ModelSafetensors);
    }
    if lower.ends_with(".onnx") {
        return Some(Format::ModelOnnx);
    }
    let is_requirements = lower.ends_with(".txt")
        && (lower.starts_with("requirements")
            || lower.ends_with("-requirements.txt")
            || lower.ends_with("_requirements.txt")
            || parent == "requirements");
    if is_requirements {
        return Some(Format::Requirements);
    }
    if lower.ends_with(".lockfile") && parent == "dependency-locks" {
        return Some(Format::GradleLock);
    }
    if lower.ends_with(".deps.json") {
        return Some(Format::DepsJson);
    }
    if lower.ends_with(".csproj") || lower.ends_with(".fsproj") || lower.ends_with(".vbproj") {
        return Some(Format::Csproj);
    }
    if lower.ends_with(".whl") {
        return Some(Format::Wheel);
    }
    if lower.ends_with(".jar") || lower.ends_with(".war") || lower.ends_with(".ear") {
        return Some(Format::Jar);
    }
    // Installed or vendored libraries name Hugging Face models in their own docs.
    let hf_ext = [".py", ".yaml", ".yml", ".toml"]
        .iter()
        .any(|e| lower.ends_with(e));
    if hf_ext
        && !["site-packages", "dist-packages", ".venv", "venv", ".tox"]
            .iter()
            .any(|d| in_dir(d))
    {
        return Some(Format::HfRefs);
    }
    binary.then_some(Format::Binary)
}

/// True when the bytes start like an ELF, Mach-O or PE executable.
pub fn looks_executable(d: &[u8]) -> bool {
    matches!(
        d.get(..4),
        Some(
            b"\x7fELF"
                | [0xca, 0xfe, 0xba, 0xbe]
                | [0xfe, 0xed, 0xfa, 0xce | 0xcf]
                | [0xce | 0xcf, 0xfa, 0xed, 0xfe]
        )
    ) || d.get(..2) == Some(b"MZ")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn names() {
        assert_eq!(detect("a/package-lock.json", false), Some(Format::NpmLock));
        assert_eq!(detect("node_modules/x/package-lock.json", false), None);
        assert_eq!(
            detect("requirements-dev.txt", false),
            Some(Format::Requirements)
        );
        assert_eq!(
            detect("requirements/base.txt", false),
            Some(Format::Requirements)
        );
        assert_eq!(
            detect("x.dist-info/METADATA", false),
            Some(Format::PyMetadata)
        );
        assert_eq!(detect("METADATA", false), None);
        assert_eq!(detect("app.jar", true), Some(Format::Jar));
        assert_eq!(detect("bin/tool", true), Some(Format::Binary));
        assert_eq!(detect("notes.txt", false), None);
        assert_eq!(detect("a/pubspec.lock", false), Some(Format::PubspecLock));
        assert_eq!(
            detect(".github/workflows/ci.yml", false),
            Some(Format::GithubActions)
        );
        assert_eq!(detect("x/y.yml", false), Some(Format::HfRefs));
        assert_eq!(detect("m/net.onnx", true), Some(Format::ModelOnnx));
        assert!(detect("m/net.onnx", true).is_some_and(Format::is_binary));
        assert_eq!(detect(".terraform/modules/a/main.tf", false), None);
        assert_eq!(detect("infra/main.tf", false), Some(Format::Terraform));
        assert_eq!(
            detect("env/conda-meta/a-1.json", false),
            Some(Format::CondaMeta)
        );
        assert_eq!(detect("venv/lib/x.py", false), None);
    }
}
