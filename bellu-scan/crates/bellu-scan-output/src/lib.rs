//! `bellu-scan-output`: JSON, SARIF, table, CycloneDX and SPDX writers for bellu-scan
//! (Requirement 4).
//!
//! Every writer is a pure function from a [`Report`] to text. Writers only
//! read [`Finding`](bellu_scan_finding::Finding)s, which already carry
//! redacted secrets, so no output format can print a raw secret value
//! (Requirement 4.10). [`write_file`] replaces the destination atomically
//! (Requirement 1.7).
//!
//! * [`Format::Json`]: the Report as pretty JSON, one trailing newline.
//! * [`Format::Sarif`]: SARIF 2.1.0, one run; see [`sarif`].
//! * [`Format::Table`]: text table, `No findings` when empty; see [`table`].
//! * [`Format::Cyclonedx`]: CycloneDX 1.6 JSON; see [`cyclonedx`].
//! * [`Format::CyclonedxXml`]: CycloneDX 1.6 XML; see [`cyclonedx_xml`].
//! * [`Format::Cbom`]: CycloneDX 1.6 cryptographic bill of materials; see [`cbom`].
//! * `--template <file>`: user template over the Report; see [`template`].
//! * [`Format::SpdxJson`], [`Format::SpdxTv`]: SPDX 2.3; see [`spdx`].
pub mod cbom;
pub mod cyclonedx;
pub mod cyclonedx_xml;
mod error;
mod file;
mod format;
pub mod sarif;
pub mod spdx;
pub mod table;
pub mod template;

use bellu_scan_finding::Report;

pub use error::OutputError;
pub use file::write_file;
pub use format::{Format, UnknownFormat};
pub use table::color_enabled;

/// Options that only affect presentation.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct RenderOptions {
    /// Emit ANSI colors in the table format. Decide with [`color_enabled`].
    pub color: bool,
}

/// Renders `report` in `format`. The text always ends in one newline.
pub fn render(
    format: Format,
    report: &Report,
    options: &RenderOptions,
) -> Result<String, OutputError> {
    match format {
        Format::Json => {
            let mut s = serde_json::to_string_pretty(report)?;
            s.push('\n');
            Ok(s)
        }
        Format::Sarif => sarif::render(report),
        Format::Table => Ok(table::render(report, options.color)),
        Format::Cyclonedx => cyclonedx::render(report),
        Format::CyclonedxXml => Ok(cyclonedx_xml::render(report)),
        Format::SpdxJson => spdx::render_json(report),
        Format::SpdxTv => Ok(spdx::render_tag_value(report)),
        Format::Cbom => cbom::render(report),
    }
}

/// Renders `report` and writes it to `out`.
pub fn write_report(
    format: Format,
    report: &Report,
    options: &RenderOptions,
    out: &mut dyn std::io::Write,
) -> Result<(), OutputError> {
    let text = render(format, report, options)?;
    out.write_all(text.as_bytes())
        .map_err(OutputError::Stream)?;
    out.flush().map_err(OutputError::Stream)
}
