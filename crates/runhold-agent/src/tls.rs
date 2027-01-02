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
 */

//! The controller connection's TLS (`buildTLSConfig` in `cmd/agent/main.go`), built once and
//! shared by enrollment and the WebSocket dial, so a private or self-signed controller is
//! reachable at enrollment too.
//!
//! `controller.tls.ca_file` replaces the system roots, as Go's `RootCAs` pool does; without it
//! the system's roots are trusted (`rustls-native-certs`, which reads `SSL_CERT_FILE` and
//! `SSL_CERT_DIR` as Go does). `skip_verify` accepts any certificate, and is ignored, with a
//! warning, when `ca_file` is set.

use std::path::{Path, PathBuf};
use std::sync::Arc;

use rustls::client::WebPkiServerVerifier;
use rustls::client::danger::{HandshakeSignatureValid, ServerCertVerified, ServerCertVerifier};
use rustls::crypto::{CryptoProvider, WebPkiSupportedAlgorithms};
use rustls::pki_types::pem::PemObject as _;
use rustls::pki_types::{CertificateDer, ServerName, UnixTime};
use rustls::{
    CertificateError, ClientConfig, DigitallySignedStruct, RootCertStore, SignatureScheme,
};

use crate::config::Tls;

/// Why the TLS settings cannot be used.
#[derive(Debug, thiserror::Error)]
#[non_exhaustive]
pub enum TlsError {
    /// The CA file cannot be read.
    #[error("read TLS CA file {path:?}: {source}")]
    ReadCaFile {
        /// The configured path.
        path: PathBuf,
        /// Why.
        source: std::io::Error,
    },
    /// The CA file holds no certificate rustls can use.
    #[error("TLS CA file {path:?}: no valid PEM certificates found")]
    NoCertificates {
        /// The configured path.
        path: PathBuf,
    },
}

/// What the client trusts.
#[derive(Debug)]
enum Trust {
    /// The system's roots.
    System,
    /// Only the CA file's certificates.
    CaFile(Anchors),
    /// Any certificate: `skip_verify` without a CA file.
    AnyCertificate,
}

/// The client configuration for `tls`.
///
/// # Errors
///
/// [`TlsError`] when `ca_file` cannot be read or holds no certificate.
pub fn client_config(tls: &Tls) -> Result<Arc<ClientConfig>, TlsError> {
    Ok(Arc::new(config_for(trust(tls)?)))
}

fn trust(tls: &Tls) -> Result<Trust, TlsError> {
    if tls.ca_file.as_os_str().is_empty() {
        return Ok(if tls.skip_verify {
            Trust::AnyCertificate
        } else {
            Trust::System
        });
    }
    let roots = ca_file_roots(&tls.ca_file)?;
    if tls.skip_verify {
        tracing::warn!(
            "controller.tls.skip_verify is true but ca_file is also set; ca_file takes precedence — skip_verify ignored"
        );
    }
    Ok(Trust::CaFile(roots))
}

/// The CA file's certificates: as roots, and as themselves for a leaf that is one of them.
#[derive(Debug)]
struct Anchors {
    roots: RootCertStore,
    certificates: Vec<CertificateDer<'static>>,
}

/// Go's `AppendCertsFromPEM`: every `CERTIFICATE` block that parses, other blocks skipped, and at
/// least one needed.
fn ca_file_roots(path: &Path) -> Result<Anchors, TlsError> {
    let pem = std::fs::read(path).map_err(|source| TlsError::ReadCaFile {
        path: path.to_owned(),
        source,
    })?;
    let mut roots = RootCertStore::empty();
    let mut certificates = Vec::new();
    for certificate in CertificateDer::pem_slice_iter(&pem).filter_map(Result::ok) {
        if roots.add(certificate.clone()).is_ok() {
            certificates.push(certificate);
        }
    }
    if certificates.is_empty() {
        return Err(TlsError::NoCertificates {
            path: path.to_owned(),
        });
    }
    Ok(Anchors {
        roots,
        certificates,
    })
}

fn provider() -> Arc<CryptoProvider> {
    Arc::new(rustls::crypto::aws_lc_rs::default_provider())
}

#[expect(
    clippy::expect_used,
    reason = "aws-lc-rs supports rustls's default protocol versions"
)]
fn config_for(trust: Trust) -> ClientConfig {
    let builder = ClientConfig::builder_with_provider(provider())
        .with_safe_default_protocol_versions()
        .expect("the aws-lc-rs provider supports the default versions");
    match trust {
        Trust::System => {
            let mut roots = RootCertStore::empty();
            let found = rustls_native_certs::load_native_certs();
            for error in &found.errors {
                tracing::warn!(err = %error, "cannot read a system certificate");
            }
            roots.add_parsable_certificates(found.certs);
            builder.with_root_certificates(roots).with_no_client_auth()
        }
        Trust::CaFile(anchors) => ca_file(builder, anchors),
        Trust::AnyCertificate => skip_verify(builder),
    }
}

/// `controller.tls.ca_file`: webpki's checks against its certificates, and Go's one-certificate
/// chain ([`PinnedOrChained`]).
#[expect(
    clippy::disallowed_methods,
    reason = "the CA-file verifier keeps webpki's checks and adds only Go's pinned-leaf chain"
)]
fn ca_file(
    builder: rustls::ConfigBuilder<ClientConfig, rustls::WantsVerifier>,
    anchors: Anchors,
) -> ClientConfig {
    builder
        .dangerous()
        .with_custom_certificate_verifier(Arc::new(PinnedOrChained::new(anchors)))
        .with_no_client_auth()
}

/// `controller.tls.skip_verify`: Go's `InsecureSkipVerify`, an operator's explicit opt-in. The
/// chain and the name are not checked; the handshake signature still is.
#[expect(
    clippy::disallowed_methods,
    reason = "controller.tls.skip_verify is the operator's explicit opt-in to any certificate"
)]
fn skip_verify(
    builder: rustls::ConfigBuilder<ClientConfig, rustls::WantsVerifier>,
) -> ClientConfig {
    builder
        .dangerous()
        .with_custom_certificate_verifier(Arc::new(AnyCertificate(
            provider().signature_verification_algorithms,
        )))
        .with_no_client_auth()
}

#[derive(Debug)]
struct AnyCertificate(WebPkiSupportedAlgorithms);

impl ServerCertVerifier for AnyCertificate {
    fn verify_server_cert(
        &self,
        _end_entity: &CertificateDer<'_>,
        _intermediates: &[CertificateDer<'_>],
        _server_name: &ServerName<'_>,
        _ocsp_response: &[u8],
        _now: UnixTime,
    ) -> Result<ServerCertVerified, rustls::Error> {
        Ok(ServerCertVerified::assertion())
    }

    fn verify_tls12_signature(
        &self,
        message: &[u8],
        cert: &CertificateDer<'_>,
        dss: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, rustls::Error> {
        rustls::crypto::verify_tls12_signature(message, cert, dss, &self.0)
    }

    fn verify_tls13_signature(
        &self,
        message: &[u8],
        cert: &CertificateDer<'_>,
        dss: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, rustls::Error> {
        rustls::crypto::verify_tls13_signature(message, cert, dss, &self.0)
    }

    fn supported_verify_schemes(&self) -> Vec<SignatureScheme> {
        self.0.supported_schemes()
    }
}

/// webpki's check against the CA file, and Go's one-certificate chain: a presented leaf that is
/// itself one of the CA file's certificates is trusted even when it is marked as a CA, which
/// webpki refuses (`CaUsedAsEndEntity`) and `openssl req -x509` produces by default. Its validity
/// dates were checked by webpki before that refusal (`check_issuer_independent_properties`), and
/// its name is checked here; its extended key usage is not, as the operator pinned it.
#[derive(Debug)]
struct PinnedOrChained {
    chained: Arc<WebPkiServerVerifier>,
    pinned: Vec<CertificateDer<'static>>,
}

impl PinnedOrChained {
    #[expect(
        clippy::expect_used,
        reason = "the store holds at least one root (ca_file_roots)"
    )]
    fn new(anchors: Anchors) -> Self {
        let chained =
            WebPkiServerVerifier::builder_with_provider(Arc::new(anchors.roots), provider())
                .build()
                .expect("a non-empty root store");
        Self {
            chained,
            pinned: anchors.certificates,
        }
    }
}

impl ServerCertVerifier for PinnedOrChained {
    fn verify_server_cert(
        &self,
        end_entity: &CertificateDer<'_>,
        intermediates: &[CertificateDer<'_>],
        server_name: &ServerName<'_>,
        ocsp_response: &[u8],
        now: UnixTime,
    ) -> Result<ServerCertVerified, rustls::Error> {
        let refused = match self.chained.verify_server_cert(
            end_entity,
            intermediates,
            server_name,
            ocsp_response,
            now,
        ) {
            Ok(verified) => return Ok(verified),
            Err(refused) => refused,
        };
        let ca_as_leaf = matches!(
            &refused,
            rustls::Error::InvalidCertificate(CertificateError::Other(other))
                if other.0.downcast_ref::<webpki::Error>() == Some(&webpki::Error::CaUsedAsEndEntity)
        );
        if !ca_as_leaf
            || !self
                .pinned
                .iter()
                .any(|pinned| pinned.as_ref() == end_entity.as_ref())
        {
            return Err(refused);
        }
        let leaf = webpki::EndEntityCert::try_from(end_entity)
            .map_err(|_| rustls::Error::InvalidCertificate(CertificateError::BadEncoding))?;
        leaf.verify_is_valid_for_subject_name(server_name)
            .map_err(|_| rustls::Error::InvalidCertificate(CertificateError::NotValidForName))?;
        Ok(ServerCertVerified::assertion())
    }

    fn verify_tls12_signature(
        &self,
        message: &[u8],
        cert: &CertificateDer<'_>,
        dss: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, rustls::Error> {
        self.chained.verify_tls12_signature(message, cert, dss)
    }

    fn verify_tls13_signature(
        &self,
        message: &[u8],
        cert: &CertificateDer<'_>,
        dss: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, rustls::Error> {
        self.chained.verify_tls13_signature(message, cert, dss)
    }

    fn supported_verify_schemes(&self) -> Vec<SignatureScheme> {
        self.chained.supported_verify_schemes()
    }
}

#[cfg(test)]
pub(crate) mod tests;
