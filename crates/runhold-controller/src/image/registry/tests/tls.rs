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

//! A certificate the client cannot trust is a TLS failure, Go's `isTLSError` (finding 164's
//! carry-over): rustls reports it inside an `io::Error` that hyper-util wraps in another, which
//! [`network`] looks through with `io::Error::get_ref`.

use std::io::Read as _;
use std::net::TcpListener;
use std::sync::Arc;

use base64::Engine as _;
use rustls::pki_types::{CertificateDer, PrivateKeyDer, PrivatePkcs8KeyDer};

use super::super::error::Failure;
use super::super::wire::network;
use crate::http::client;

/// A self-signed P-256 certificate for `localhost` and `127.0.0.1`, valid to 2126, made for
/// this test only: no store trusts it.
const CERTIFICATE: &[&str] = &[
    "MIIBmzCCAUGgAwIBAgIUYSyxAl+0GWTTkj3Fn+88RP94RlIwCgYIKoZIzj0EAwIwFDESMBAGA1UEAwwJ",
    "bG9jYWxob3N0MCAXDTI2MTEyMzE2NDQxN1oYDzIxMjYxMDMwMTY0NDE3WjAUMRIwEAYDVQQDDAlsb2Nh",
    "bGhvc3QwWTATBgcqhkjOPQIBBggqhkjOPQMBBwNCAAQoBUaPM30QYPVBgRwW3M4nN8iaXM//IWMeIsOX",
    "qq0RVJgnfHvJrQujhLp4Tw/FEbgo4kbP+M5OATWSeszgMMGyo28wbTAdBgNVHQ4EFgQUVNSaV/G3brHB",
    "OxE7MrzDe9XP1kQwHwYDVR0jBBgwFoAUVNSaV/G3brHBOxE7MrzDe9XP1kQwDwYDVR0TAQH/BAUwAwEB",
    "/zAaBgNVHREEEzARgglsb2NhbGhvc3SHBH8AAAEwCgYIKoZIzj0EAwIDSAAwRQIgfUNtRkqSvR3P/kWm",
    "tTrJuAB0rEyYBaqrEVDKlkjqsVkCIQCA1Va6ph6OnzqcCbYGRl53ycwsd33zSpcjOrlI52EALw==",
];

/// Its PKCS #8 key; it secures nothing but this test's handshake.
const KEY: &[&str] = &[
    "MIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQg+xHXheAUM2bWCLTaVIWa44WottY51JZi",
    "3oz/4TVvoOWhRANCAAQoBUaPM30QYPVBgRwW3M4nN8iaXM//IWMeIsOXqq0RVJgnfHvJrQujhLp4Tw/F",
    "Ebgo4kbP+M5OATWSeszgMMGy",
];

fn der(lines: &[&str]) -> Vec<u8> {
    base64::engine::general_purpose::STANDARD
        .decode(lines.concat())
        .expect("valid base64")
}

/// A TLS server on a loopback port presenting [`CERTIFICATE`] to one client.
fn serve_once() -> u16 {
    let config = rustls::ServerConfig::builder_with_provider(Arc::new(
        rustls::crypto::aws_lc_rs::default_provider(),
    ))
    .with_safe_default_protocol_versions()
    .expect("TLS versions")
    .with_no_client_auth()
    .with_single_cert(
        vec![CertificateDer::from(der(CERTIFICATE))],
        PrivateKeyDer::Pkcs8(PrivatePkcs8KeyDer::from(der(KEY))),
    )
    .expect("a server certificate");
    let listener = TcpListener::bind("127.0.0.1:0").expect("a loopback listener");
    let port = listener.local_addr().expect("its address").port();
    std::thread::spawn(move || {
        if let Ok((stream, _)) = listener.accept()
            && let Ok(connection) = rustls::ServerConnection::new(Arc::new(config))
        {
            // The client aborts the handshake; the read ends with that.
            let mut tls = rustls::StreamOwned::new(connection, stream);
            let _aborted = tls.read(&mut [0; 1]);
        }
    });
    port
}

/// No Go test: Go's `isTLSError` over an `x509.UnknownAuthorityError`, which the registry
/// tests reach only through injected errors.
/// A self-signed certificate is an untrusted certificate, the failure the engine classes `tls`.
#[tokio::test]
async fn a_self_signed_certificate_is_untrusted() {
    let port = serve_once();
    let client = client::build(|builder| builder.redirect(reqwest::redirect::Policy::none()))
        .expect("a client");
    let error = client
        .get(format!("https://127.0.0.1:{port}/v2/"))
        .send()
        .await
        .expect_err("the handshake fails");
    let Failure::Network {
        untrusted_certificate,
        text,
        ..
    } = network(&error)
    else {
        panic!("not a network failure: {error}");
    };
    assert!(untrusted_certificate, "not seen as untrusted: {text}");
}
