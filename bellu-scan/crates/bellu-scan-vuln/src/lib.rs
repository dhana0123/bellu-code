//! `bellu-scan-vuln`: Vulnerability advisory lookup and version matching for bellu-scan.
//!
//! Task 11.2 provides the per-ecosystem comparers ([`version`]) and the local OSV
//! range matcher ([`range`]). Task 11.3 adds the BSKG/OSV client ([`client`]) behind a
//! [`Transport`] trait and its use of the Advisory_Cache. Task 11.4 adds alias
//! grouping ([`group`]), CVSS scoring ([`cvss`]), severity ([`severity`]) and
//! the [`VulnEngine`] ([`engine`]).
//!
//! Study_Note: `~/scanner-ref/notes/vuln.md`.

pub mod client;
pub mod cvss;
mod cvss4;
mod cvss4_table;
pub mod engine;
pub mod group;
#[cfg(feature = "https")]
pub mod https;
pub mod osv;
pub mod purl;
pub mod range;
pub mod record;
pub mod severity;
pub mod transport;
pub mod version;
pub mod vex;

#[cfg(test)]
mod client_tests;
#[cfg(test)]
mod range_tests;

pub use client::{ApiKey, ClientConfig, Lookup, Resolved, Source, VulnClient};
pub use engine::{ENGINE_VERSION, RULE_ID, VulnEngine, osv_ecosystem};
pub use group::{Group, group_records};
#[cfg(feature = "https")]
pub use https::HttpsTransport;
pub use osv::Advisory;
pub use purl::query_purl;
pub use range::{MatchError, MatchResult, MatchWarning, PackageRef, match_advisory};
pub use record::Record;
pub use severity::{Assessment, assess};
pub use transport::{HttpRequest, HttpResponse, Method, Transport, TransportError};
pub use version::{Scheme, Version, VersionError};
pub use vex::{MAX_VEX_BYTES, VexDocument};
