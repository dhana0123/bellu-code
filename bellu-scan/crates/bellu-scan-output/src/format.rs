use std::fmt;
use std::str::FromStr;

/// An output format selectable with `--format`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Format {
    Json,
    Sarif,
    Table,
    Cyclonedx,
    CyclonedxXml,
    SpdxJson,
    SpdxTv,
    Cbom,
}

impl Format {
    pub const ALL: [Format; 8] = [
        Format::Json,
        Format::Sarif,
        Format::Table,
        Format::Cyclonedx,
        Format::CyclonedxXml,
        Format::SpdxJson,
        Format::SpdxTv,
        Format::Cbom,
    ];

    pub const fn as_str(self) -> &'static str {
        match self {
            Format::Json => "json",
            Format::Sarif => "sarif",
            Format::Table => "table",
            Format::Cyclonedx => "cyclonedx",
            Format::CyclonedxXml => "cyclonedx-xml",
            Format::SpdxJson => "spdx-json",
            Format::SpdxTv => "spdx-tv",
            Format::Cbom => "cbom",
        }
    }
}

impl fmt::Display for Format {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

/// `--format` value that names no supported format.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct UnknownFormat(pub String);

impl fmt::Display for UnknownFormat {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "unknown format `{}` (expected json, sarif, table, cyclonedx, cyclonedx-xml, spdx-json, spdx-tv or cbom)",
            self.0
        )
    }
}

impl std::error::Error for UnknownFormat {}

impl FromStr for Format {
    type Err = UnknownFormat;
    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Format::ALL
            .into_iter()
            .find(|f| f.as_str() == s)
            .ok_or_else(|| UnknownFormat(s.to_owned()))
    }
}
