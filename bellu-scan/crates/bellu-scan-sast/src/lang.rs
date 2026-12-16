//! Language selection from the file extension (Req 17.2, 17.3).

use std::path::Path;

/// A supported language (Milestone 1, plus PHP, Ruby, C#, Kotlin, Rust, C and C++ at Milestone 2, Swift, Scala, Groovy, Bash, Solidity and Apex at Milestone 3). TypeScript and TSX use different grammars;
/// JavaScript (including JSX and `.mjs`/`.cjs`) uses one grammar with JSX.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub enum Language {
    JavaScript,
    TypeScript,
    Tsx,
    Python,
    Go,
    Java,
    Php,
    Ruby,
    CSharp,
    Kotlin,
    Rust,
    C,
    Cpp,
    Swift,
    Scala,
    Groovy,
    Bash,
    Solidity,
    Apex,
}

impl Language {
    pub const ALL: [Language; 19] = [
        Language::JavaScript,
        Language::TypeScript,
        Language::Tsx,
        Language::Python,
        Language::Go,
        Language::Java,
        Language::Php,
        Language::Ruby,
        Language::CSharp,
        Language::Kotlin,
        Language::Rust,
        Language::C,
        Language::Cpp,
        Language::Swift,
        Language::Scala,
        Language::Groovy,
        Language::Bash,
        Language::Solidity,
        Language::Apex,
    ];

    /// Language of a bare extension (no dot), case-sensitive like the Walker.
    pub fn from_extension(ext: &str) -> Option<Language> {
        Some(match ext {
            "js" | "mjs" | "cjs" | "jsx" => Language::JavaScript,
            "ts" | "mts" | "cts" => Language::TypeScript,
            "tsx" => Language::Tsx,
            "py" => Language::Python,
            "go" => Language::Go,
            "java" => Language::Java,
            "php" | "phtml" => Language::Php,
            "rb" | "rake" | "gemspec" | "ru" => Language::Ruby,
            "cs" => Language::CSharp,
            "kt" | "kts" => Language::Kotlin,
            "rs" => Language::Rust,
            // `.h` is read as C; a C++ header with classes parses with errors.
            "c" | "h" => Language::C,
            "cc" | "cpp" | "cxx" | "c++" | "hpp" | "hh" | "hxx" | "h++" | "ipp" => Language::Cpp,
            "swift" => Language::Swift,
            "scala" | "sc" => Language::Scala,
            "groovy" | "gradle" | "gvy" | "gy" => Language::Groovy,
            "sh" | "bash" => Language::Bash,
            "sol" => Language::Solidity,
            "cls" | "trigger" | "apex" => Language::Apex,
            _ => return None,
        })
    }

    pub fn from_path(path: &Path) -> Option<Language> {
        Language::from_extension(path.extension()?.to_str()?)
    }

    /// Name used in rule files (`languages:`). TSX is a grammar variant of
    /// `typescript`, so rules never name it separately.
    pub fn rule_name(self) -> &'static str {
        match self {
            Language::JavaScript => "javascript",
            Language::TypeScript | Language::Tsx => "typescript",
            Language::Python => "python",
            Language::Go => "go",
            Language::Java => "java",
            Language::Php => "php",
            Language::Ruby => "ruby",
            Language::CSharp => "csharp",
            Language::Kotlin => "kotlin",
            Language::Rust => "rust",
            Language::C => "c",
            Language::Cpp => "cpp",
            Language::Swift => "swift",
            Language::Scala => "scala",
            Language::Groovy => "groovy",
            Language::Bash => "bash",
            Language::Solidity => "solidity",
            Language::Apex => "apex",
        }
    }

    /// Parses a rule-file language name. `None` means unsupported (Req 17.10).
    pub fn from_rule_name(name: &str) -> Option<&'static [Language]> {
        Some(match name {
            "javascript" | "js" => &[Language::JavaScript],
            "typescript" | "ts" => &[Language::TypeScript, Language::Tsx],
            "python" | "py" => &[Language::Python],
            "go" => &[Language::Go],
            "java" => &[Language::Java],
            "php" => &[Language::Php],
            "ruby" | "rb" => &[Language::Ruby],
            "csharp" | "cs" => &[Language::CSharp],
            "kotlin" | "kt" => &[Language::Kotlin],
            "rust" | "rs" => &[Language::Rust],
            "c" => &[Language::C],
            "cpp" | "c++" | "cxx" => &[Language::Cpp],
            "swift" => &[Language::Swift],
            "scala" => &[Language::Scala],
            "groovy" => &[Language::Groovy],
            "bash" | "sh" | "shell" => &[Language::Bash],
            "solidity" | "sol" => &[Language::Solidity],
            "apex" => &[Language::Apex],
            _ => return None,
        })
    }

    pub(crate) fn grammar(self) -> tree_sitter::Language {
        let entry = match self {
            Language::JavaScript => tree_sitter_javascript::LANGUAGE,
            Language::TypeScript => tree_sitter_typescript::LANGUAGE_TYPESCRIPT,
            Language::Tsx => tree_sitter_typescript::LANGUAGE_TSX,
            Language::Python => tree_sitter_python::LANGUAGE,
            Language::Go => tree_sitter_go::LANGUAGE,
            Language::Java => tree_sitter_java::LANGUAGE,
            Language::Php => tree_sitter_php::LANGUAGE_PHP,
            Language::Ruby => tree_sitter_ruby::LANGUAGE,
            Language::CSharp => tree_sitter_c_sharp::LANGUAGE,
            Language::Kotlin => tree_sitter_kotlin_ng::LANGUAGE,
            Language::Rust => tree_sitter_rust::LANGUAGE,
            Language::C => tree_sitter_c::LANGUAGE,
            Language::Cpp => tree_sitter_cpp::LANGUAGE,
            Language::Swift => tree_sitter_swift::LANGUAGE,
            Language::Scala => tree_sitter_scala::LANGUAGE,
            Language::Groovy => tree_sitter_groovy::LANGUAGE,
            Language::Bash => tree_sitter_bash::LANGUAGE,
            Language::Solidity => tree_sitter_solidity::LANGUAGE,
            Language::Apex => tree_sitter_sfapex::apex::LANGUAGE,
        };
        entry.into()
    }
}
