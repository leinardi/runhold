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

use std::path::{Path, PathBuf};
use std::sync::Arc;

use rustls::pki_types::ServerName;
use rustls::version::{TLS12, TLS13};
use rustls::{
    ClientConnection, NamedGroup, ProtocolVersion, ServerConfig, ServerConnection,
    SupportedProtocolVersion,
};

use super::{TlsError, Trust, client_config, trust};
use crate::config::Tls;
use crate::test_support::SelfSigned;

fn tls(ca_file: &Path, skip_verify: bool) -> Tls {
    Tls {
        ca_file: ca_file.to_owned(),
        skip_verify,
    }
}

/// A file holding `content`, kept while the directory lives.
#[expect(
    clippy::disallowed_methods,
    reason = "a test writes the CA file it reads"
)]
pub(crate) fn file(dir: &tempfile::TempDir, content: &str) -> PathBuf {
    let path = dir.path().join("ca.pem");
    std::fs::write(&path, content).expect("write");
    path
}

/// Go: `TestBuildTLSConfig_NoCA_NoSkipVerify`
#[test]
fn build_tls_config_no_ca_no_skip_verify() {
    let found = trust(&tls(Path::new(""), false)).expect("valid");
    assert!(matches!(found, Trust::System), "{found:?}");
}

/// Without a CA file, `skip_verify` accepts any certificate.
#[test]
fn build_tls_config_skip_verify_without_ca() {
    let found = trust(&tls(Path::new(""), true)).expect("valid");
    assert!(matches!(found, Trust::AnyCertificate), "{found:?}");
}

/// Go: `TestBuildTLSConfig_ValidCA`
#[test]
fn build_tls_config_valid_ca() {
    let dir = tempfile::tempdir().expect("tempdir");
    let path = file(&dir, &SelfSigned::new().pem);
    let found = trust(&tls(&path, false)).expect("valid");
    let Trust::CaFile(anchors) = found else {
        panic!("{found:?} does not trust the CA file");
    };
    assert_eq!(anchors.roots.len(), 1);
}

/// Go: `TestBuildTLSConfig_InvalidCAPath`
#[test]
fn build_tls_config_invalid_ca_path() {
    let error = trust(&tls(Path::new("/nonexistent/path/ca.pem"), false)).expect_err("refused");
    assert!(matches!(error, TlsError::ReadCaFile { .. }), "{error:?}");
    assert!(
        error
            .to_string()
            .starts_with("read TLS CA file \"/nonexistent/path/ca.pem\": "),
        "{error}"
    );
}

/// Go: `TestBuildTLSConfig_MalformedPEM`
#[test]
fn build_tls_config_malformed_pem() {
    let dir = tempfile::tempdir().expect("tempdir");
    let path = file(&dir, "not valid PEM data\n");
    let error = trust(&tls(&path, false)).expect_err("refused");
    assert_eq!(
        error.to_string(),
        format!("TLS CA file {path:?}: no valid PEM certificates found")
    );
}

/// Go: `TestBuildTLSConfig_SkipVerifyAndCA`: the CA file takes precedence.
#[test]
fn build_tls_config_skip_verify_and_ca() {
    let dir = tempfile::tempdir().expect("tempdir");
    let path = file(&dir, &SelfSigned::new().pem);
    let found = trust(&tls(&path, true)).expect("valid");
    assert!(matches!(found, Trust::CaFile(_)), "{found:?}");
}

/// The handshake of a client configured by `settings` with `server` at 127.0.0.1, in memory: the
/// version and the key exchange group it settled.
fn handshake(
    settings: &Tls,
    server: Arc<ServerConfig>,
) -> Result<(ProtocolVersion, NamedGroup), rustls::Error> {
    let config = client_config(settings).expect("valid");
    let name = ServerName::try_from("127.0.0.1").expect("a server name");
    let mut client = ClientConnection::new(config, name)?;
    let mut server = ServerConnection::new(server)?;
    while client.is_handshaking() || server.is_handshaking() {
        let mut sent = Vec::new();
        client.write_tls(&mut sent).expect("to memory");
        server.read_tls(&mut sent.as_slice()).expect("from memory");
        server.process_new_packets()?;
        let mut answered = Vec::new();
        server.write_tls(&mut answered).expect("to memory");
        client
            .read_tls(&mut answered.as_slice())
            .expect("from memory");
        client.process_new_packets()?;
        assert!(
            !(sent.is_empty() && answered.is_empty()),
            "the handshake stalled"
        );
    }
    let group = client
        .negotiated_key_exchange_group()
        .expect("a key exchange");
    Ok((client.protocol_version().expect("a version"), group.name()))
}

/// Both ways to trust a private controller verify its signatures at TLS 1.2 and 1.3, and the
/// post-quantum key exchange is the first choice where the version has it.
#[test]
fn a_private_controller_is_reached_at_each_version() {
    let certificate = SelfSigned::new();
    let dir = tempfile::tempdir().expect("tempdir");
    let path = file(&dir, &certificate.pem);
    let group_at = |settings: &Tls, version: &'static SupportedProtocolVersion| {
        let (found, group) =
            handshake(settings, certificate.server_config(&[version])).expect("a handshake");
        assert_eq!(found, version.version, "{settings:?}");
        group
    };
    for settings in [tls(&path, false), tls(Path::new(""), true)] {
        assert_eq!(group_at(&settings, &TLS13), NamedGroup::X25519MLKEM768);
        assert_ne!(group_at(&settings, &TLS12), NamedGroup::X25519MLKEM768);
    }
}

/// With the system's roots a private controller is refused.
#[test]
fn a_private_controller_is_refused_by_the_system_s_roots() {
    let certificate = SelfSigned::for_name("127.0.0.1");
    let refused = handshake(
        &tls(Path::new(""), false),
        certificate.server_config(rustls::DEFAULT_VERSIONS),
    )
    .expect_err("refused");
    assert!(
        matches!(refused, rustls::Error::InvalidCertificate(_)),
        "{refused:?}"
    );
}

/// The agent offers no ALPN protocol, and leaves the process without a default provider.
#[test]
fn the_configuration_names_its_provider_and_no_alpn() {
    let config = client_config(&tls(Path::new(""), false)).expect("valid");
    assert!(config.alpn_protocols.is_empty());
    assert!(rustls::crypto::CryptoProvider::get_default().is_none());
}
