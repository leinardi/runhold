/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 *
 */

//! The controller's HTTP client (`&http.Client{}`), one constructor for the webhooks and the
//! registry: rustls on aws-lc-rs with the system's roots, as Go trusts the system pool (finding
//! 134), over HTTP/1.1.
//!
//! reqwest's own TLS set-up is not used: the features that bring its roots bring ring as well, and
//! without them a client built on its own panics for want of a provider. So `build` gives it a
//! finished configuration, which names the provider instead of reading the process's default, and
//! this crate's `clippy.toml` refuses reqwest's own constructors.

use std::sync::Arc;

use rustls::{ClientConfig, RootCertStore};
use rustls_native_certs::CertificateResult;

/// Why a client could not be built.
#[derive(Debug, thiserror::Error)]
#[non_exhaustive]
pub enum ClientError {
    /// The system's store holds certificates, and none of them can be used. The text is the one
    /// reqwest gives when it reads the store itself.
    #[error("builder error")]
    Roots(#[source] RootsError),
    /// reqwest's failure.
    #[error(transparent)]
    Client(#[from] reqwest::Error),
}

/// What reading the system's store ended with.
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct RootsError(String);

/// A client with the system's roots, set up by `configure`.
///
/// # Errors
///
/// [`ClientError`] when the system's store holds only unusable certificates, or reqwest refuses
/// the settings.
pub(crate) fn build(
    configure: impl FnOnce(reqwest::ClientBuilder) -> reqwest::ClientBuilder,
) -> Result<reqwest::Client, ClientError> {
    build_trusting(rustls_native_certs::load_native_certs(), configure)
}

#[expect(
    clippy::disallowed_methods,
    reason = "the one constructor: this builder is given its TLS"
)]
fn build_trusting(
    found: CertificateResult,
    configure: impl FnOnce(reqwest::ClientBuilder) -> reqwest::ClientBuilder,
) -> Result<reqwest::Client, ClientError> {
    let tls = tls_config(roots(found)?);
    Ok(configure(reqwest::Client::builder().use_preconfigured_tls(tls)).build()?)
}

/// The certificates `found` as roots, by reqwest's rules: one that does not parse is skipped, a
/// store with none at all is accepted, and a store with nothing but unusable ones is refused.
fn roots(found: CertificateResult) -> Result<RootCertStore, ClientError> {
    let CertificateResult { certs, errors, .. } = found;
    let mut roots = RootCertStore::empty();
    let (valid, invalid) = roots.add_parsable_certificates(certs);
    if valid == 0 && invalid > 0 {
        let text = if errors.is_empty() {
            "zero valid certificates found in native root store".to_owned()
        } else {
            errors
                .iter()
                .map(ToString::to_string)
                .collect::<Vec<_>>()
                .join("\n")
        };
        return Err(ClientError::Roots(RootsError(text)));
    }
    Ok(roots)
}

/// reqwest's own configuration for these roots: TLS 1.2 and 1.3, SNI, no client certificate, and
/// ALPN offering HTTP/1.1 alone.
#[expect(
    clippy::expect_used,
    reason = "aws-lc-rs supports rustls's default protocol versions"
)]
fn tls_config(roots: RootCertStore) -> ClientConfig {
    let provider = Arc::new(rustls::crypto::aws_lc_rs::default_provider());
    let mut config = ClientConfig::builder_with_provider(provider)
        .with_safe_default_protocol_versions()
        .expect("the aws-lc-rs provider supports the default versions")
        .with_root_certificates(roots)
        .with_no_client_auth();
    config.alpn_protocols = vec![b"http/1.1".to_vec()];
    config
}

#[cfg(test)]
mod tests;
