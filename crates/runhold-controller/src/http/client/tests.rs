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

use std::path::Path;
use std::sync::Arc;

use rcgen::{CertificateParams, KeyPair};
use rustls::pki_types::pem::PemObject as _;
use rustls::pki_types::{CertificateDer, PrivateKeyDer};
use rustls::{NamedGroup, ProtocolVersion, SupportedProtocolVersion};
use rustls_native_certs::CertificateResult;
use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _};
use tokio::net::TcpListener;
use tokio_rustls::TlsAcceptor;

use super::{ClientError, build, build_trusting};

/// What a server saw of one handshake.
#[derive(Debug, PartialEq, Eq)]
struct Handshake {
    version: Option<ProtocolVersion>,
    group: Option<NamedGroup>,
    alpn: Option<Vec<u8>>,
    server_name: Option<String>,
}

/// A TLS server for `localhost` that takes one request and answers 200, at the TLS versions given.
struct Server {
    url: String,
    certificate: CertificateDer<'static>,
    handshake: tokio::task::JoinHandle<std::io::Result<Handshake>>,
}

async fn serve_once(versions: &[&'static SupportedProtocolVersion]) -> Server {
    let key = KeyPair::generate().expect("a key");
    let pem = CertificateParams::new(vec!["localhost".to_owned()])
        .expect("certificate params")
        .self_signed(&key)
        .expect("a certificate")
        .pem();
    let certificate = CertificateDer::from_pem_slice(pem.as_bytes()).expect("PEM");
    let mut config = rustls::ServerConfig::builder_with_provider(Arc::new(
        rustls::crypto::aws_lc_rs::default_provider(),
    ))
    .with_protocol_versions(versions)
    .expect("versions")
    .with_no_client_auth()
    .with_single_cert(
        vec![certificate.clone()],
        PrivateKeyDer::from_pem_slice(key.serialize_pem().as_bytes()).expect("key PEM"),
    )
    .expect("a server config");
    // A server that prefers HTTP/2, which the client must not take up.
    config.alpn_protocols = vec![b"h2".to_vec(), b"http/1.1".to_vec()];
    let acceptor = TlsAcceptor::from(Arc::new(config));
    let listener = TcpListener::bind("127.0.0.1:0").await.expect("a listener");
    let port = listener.local_addr().expect("its address").port();
    let handshake = tokio::spawn(async move {
        let (stream, _) = listener.accept().await?;
        let mut tls = acceptor.accept(stream).await?;
        let (_, connection) = tls.get_ref();
        let handshake = Handshake {
            version: connection.protocol_version(),
            group: connection
                .negotiated_key_exchange_group()
                .map(rustls::crypto::SupportedKxGroup::name),
            alpn: connection.alpn_protocol().map(<[u8]>::to_vec),
            server_name: connection.server_name().map(str::to_owned),
        };
        let _ = tls.read(&mut [0; 1024]).await?;
        tls.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
            .await?;
        tls.shutdown().await?;
        Ok(handshake)
    });
    Server {
        url: format!("https://localhost:{port}/"),
        certificate,
        handshake,
    }
}

fn store(certs: Vec<CertificateDer<'static>>) -> CertificateResult {
    let mut found = CertificateResult::default();
    found.certs = certs;
    found
}

/// What the server saw of a client that trusts its certificate, and the answer's status.
async fn exchange(versions: &[&'static SupportedProtocolVersion]) -> Handshake {
    let server = serve_once(versions).await;
    let client = build_trusting(store(vec![server.certificate]), |builder| {
        builder.no_proxy()
    })
    .expect("a client");
    let response = client.get(&server.url).send().await.expect("an answer");
    assert_eq!(response.status(), 200);
    server
        .handshake
        .await
        .expect("the server")
        .expect("a handshake")
}

/// The post-quantum key exchange is the client's first choice, over HTTP/1.1, with SNI.
#[tokio::test]
async fn tls_13_uses_the_post_quantum_group_and_http_1() {
    assert_eq!(
        exchange(&[&rustls::version::TLS13]).await,
        Handshake {
            version: Some(ProtocolVersion::TLSv1_3),
            group: Some(NamedGroup::X25519MLKEM768),
            alpn: Some(b"http/1.1".to_vec()),
            server_name: Some("localhost".to_owned()),
        }
    );
}

/// A server that speaks nothing newer than TLS 1.2 still gets its request.
#[tokio::test]
async fn a_tls_12_server_is_still_served() {
    let handshake = exchange(&[&rustls::version::TLS12]).await;
    assert_eq!(handshake.version, Some(ProtocolVersion::TLSv1_2));
    assert_eq!(handshake.alpn.as_deref(), Some(b"http/1.1".as_slice()));
}

/// Only the store's roots are trusted, so a server they do not vouch for is refused.
#[tokio::test]
async fn a_certificate_outside_the_store_is_refused() {
    let server = serve_once(rustls::DEFAULT_VERSIONS).await;
    let other = serve_once(rustls::DEFAULT_VERSIONS).await;
    let client = build_trusting(
        store(vec![other.certificate]),
        reqwest::ClientBuilder::no_proxy,
    )
    .expect("a client");
    let error = client.get(&server.url).send().await.expect_err("refused");
    let text = crate::audit::sink::error_text(error);
    assert!(text.contains("invalid peer certificate"), "{text}");
}

/// The system's store is read without the process having a default provider installed.
#[test]
fn the_system_client_needs_no_installed_provider() {
    build(|builder| builder).expect("a client");
    assert!(rustls::crypto::CryptoProvider::get_default().is_none());
}

/// reqwest's rules for the store: an empty one is accepted, one with nothing usable is refused
/// with its text, and an unusable certificate beside a usable one is skipped.
#[tokio::test]
async fn an_unusable_store_is_refused_as_reqwest_refuses_it() {
    let garbage = || CertificateDer::from(vec![0_u8; 8]);
    build_trusting(CertificateResult::default(), |builder| builder).expect("an empty store");

    let server = serve_once(rustls::DEFAULT_VERSIONS).await;
    build_trusting(store(vec![garbage(), server.certificate]), |builder| {
        builder
    })
    .expect("one usable certificate");

    let refused = |found| {
        let error = build_trusting(found, |builder| builder).expect_err("nothing usable");
        assert_eq!(error.to_string(), "builder error");
        let ClientError::Roots(source) = error else {
            panic!("not about the roots: {error:?}");
        };
        source.to_string()
    };
    assert_eq!(
        refused(store(vec![garbage()])),
        "zero valid certificates found in native root store"
    );
    let mut found =
        rustls_native_certs::load_certs_from_paths(Some(Path::new("/nonexistent/ca.pem")), None);
    let [unreadable] = found.errors.as_slice() else {
        panic!("one error, for the missing file: {:?}", found.errors);
    };
    let expected = unreadable.to_string();
    assert!(expected.contains("/nonexistent/ca.pem"), "{expected:?}");
    found.certs.push(garbage());
    assert_eq!(refused(found), expected);
}
