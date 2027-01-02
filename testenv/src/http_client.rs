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

//! The harness's HTTP client: every reqwest client here starts from [`builder`].
//!
//! The harness speaks `http://` to the loopback alone. Its tests are built with the controller,
//! though, whose reqwest has rustls and no cryptography provider, and a client left to find one
//! panics. So the TLS is given, on aws-lc-rs, and trusts nobody.

use std::sync::Arc;

use rustls::{ClientConfig, RootCertStore};

/// A client builder that ignores the proxy of the developer's shell, which must not route the
/// suite's requests, and refuses every TLS server.
pub fn builder() -> reqwest::ClientBuilder {
    reqwest::Client::builder()
        .no_proxy()
        .use_preconfigured_tls(tls_config())
}

#[expect(
    clippy::expect_used,
    reason = "aws-lc-rs supports rustls's default protocol versions"
)]
fn tls_config() -> ClientConfig {
    let provider = Arc::new(rustls::crypto::aws_lc_rs::default_provider());
    ClientConfig::builder_with_provider(provider)
        .with_safe_default_protocol_versions()
        .expect("the aws-lc-rs provider supports the default versions")
        .with_root_certificates(RootCertStore::empty())
        .with_no_client_auth()
}
