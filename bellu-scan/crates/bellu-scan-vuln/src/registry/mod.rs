//! Pulling images from a registry (Requirement 27.2, 27.3, task 21.48) and
//! listing tags for the base-image check (Requirement 27.8).
//!
//! Everything goes through [`crate::https::HttpsTransport`], so TLS (rustls),
//! the `BELLU_SCAN_PROXY_UNIX` tunnel and the request deadlines are the ones
//! of the vulnerability client. Study_Note: `~/scanner-ref/notes/images.md`.
mod client;
pub mod creds;

#[cfg(test)]
mod tests;

pub use client::{BlobKind, Platform, Pulled, RegistryError, RegistryOptions, list_tags, pull};
pub use creds::{ConfigLookup, Credentials, from_docker_config, from_env};
