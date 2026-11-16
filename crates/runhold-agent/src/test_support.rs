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

//! What the agent's tests share: a self-signed certificate for `127.0.0.1` and a scripted HTTP
//! server (Go's `httptest`), plain or TLS, that answers each request as a test says.

use std::net::SocketAddr;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};

use rcgen::{CertificateParams, IsCa, KeyPair};
use rustls::ServerConfig;
use rustls::pki_types::pem::PemObject as _;
use rustls::pki_types::{CertificateDer, PrivateKeyDer};
use tokio::io::{AsyncRead, AsyncReadExt as _, AsyncWrite, AsyncWriteExt as _};
use tokio::net::TcpListener;
use tokio_rustls::TlsAcceptor;

/// A self-signed CA certificate valid for `127.0.0.1`, with its key.
pub(crate) struct SelfSigned {
    /// The certificate as PEM, for `controller.tls.ca_file`.
    pub(crate) pem: String,
    certificate: CertificateDer<'static>,
    key: PrivateKeyDer<'static>,
}

impl SelfSigned {
    pub(crate) fn new() -> Self {
        Self::for_name("127.0.0.1")
    }

    /// The same, valid for `name` only.
    pub(crate) fn for_name(name: &str) -> Self {
        let key = KeyPair::generate().expect("a key");
        let mut params = CertificateParams::new(vec![name.to_owned()]).expect("certificate params");
        params.is_ca = IsCa::Ca(rcgen::BasicConstraints::Unconstrained);
        let certificate = params.self_signed(&key).expect("a certificate");
        let pem = certificate.pem();
        Self {
            certificate: CertificateDer::from_pem_slice(pem.as_bytes()).expect("PEM"),
            key: PrivateKeyDer::from_pem_slice(key.serialize_pem().as_bytes()).expect("key PEM"),
            pem,
        }
    }

    fn server_config(&self) -> Arc<ServerConfig> {
        Arc::new(
            ServerConfig::builder_with_provider(Arc::new(rustls::crypto::ring::default_provider()))
                .with_safe_default_protocol_versions()
                .expect("versions")
                .with_no_client_auth()
                .with_single_cert(vec![self.certificate.clone()], self.key.clone_key())
                .expect("server config"),
        )
    }
}

/// One request as the server read it.
#[derive(Debug, Clone)]
pub(crate) struct Seen {
    /// The request line and headers.
    pub(crate) head: String,
    /// The body.
    pub(crate) body: Vec<u8>,
}

impl Seen {
    /// The value of header `name` (any case), if sent.
    pub(crate) fn header(&self, name: &str) -> Option<&str> {
        self.head.lines().skip(1).find_map(|line| {
            let (key, value) = line.split_once(':')?;
            key.eq_ignore_ascii_case(name).then(|| value.trim())
        })
    }
}

/// What the server does with a request.
pub(crate) enum Answer {
    /// Writes this status, these headers and this body, and closes.
    Respond(u16, Vec<(String, String)>, String),
    /// Closes the connection without an answer.
    Close,
    /// Never answers.
    Hang,
}

impl Answer {
    pub(crate) fn status(status: u16) -> Self {
        Self::Respond(status, Vec::new(), String::new())
    }

    pub(crate) fn enrolled() -> Self {
        Self::Respond(
            201,
            vec![("Content-Type".to_owned(), "application/json".to_owned())],
            "{\"agentId\":\"agent-1\",\"agentToken\":\"tok-1\"}\n".to_owned(),
        )
    }
}

type Script = dyn Fn(usize, &Seen) -> Answer + Send + Sync;

/// A scripted server: request `n` (from 0) is answered as the script says.
pub(crate) struct Server {
    pub(crate) addr: SocketAddr,
    requests: Arc<AtomicUsize>,
    seen: Arc<Mutex<Vec<Seen>>>,
    task: tokio::task::JoinHandle<()>,
}

impl Drop for Server {
    fn drop(&mut self) {
        self.task.abort();
    }
}

impl Server {
    /// A plain HTTP server.
    pub(crate) async fn http(
        script: impl Fn(usize, &Seen) -> Answer + Send + Sync + 'static,
    ) -> Self {
        let listener = TcpListener::bind("127.0.0.1:0").await.expect("bind");
        Self::serve(listener, None, Arc::new(script))
    }

    /// An HTTPS server presenting `certificate`.
    pub(crate) async fn https(
        certificate: &SelfSigned,
        script: impl Fn(usize, &Seen) -> Answer + Send + Sync + 'static,
    ) -> Self {
        let listener = TcpListener::bind("127.0.0.1:0").await.expect("bind");
        let acceptor = TlsAcceptor::from(certificate.server_config());
        Self::serve(listener, Some(acceptor), Arc::new(script))
    }

    /// A plain server on `listener`, which a test bound itself.
    pub(crate) fn on(
        listener: TcpListener,
        script: impl Fn(usize, &Seen) -> Answer + Send + Sync + 'static,
    ) -> Self {
        Self::serve(listener, None, Arc::new(script))
    }

    fn serve(listener: TcpListener, tls: Option<TlsAcceptor>, script: Arc<Script>) -> Self {
        let addr = listener.local_addr().expect("address");
        let requests = Arc::new(AtomicUsize::new(0));
        let seen = Arc::new(Mutex::new(Vec::new()));
        let task = {
            let (requests, seen) = (Arc::clone(&requests), Arc::clone(&seen));
            tokio::spawn(async move {
                loop {
                    let Ok((tcp, _)) = listener.accept().await else {
                        return;
                    };
                    let (requests, seen, script, tls) = (
                        Arc::clone(&requests),
                        Arc::clone(&seen),
                        Arc::clone(&script),
                        tls.clone(),
                    );
                    tokio::spawn(async move {
                        match tls {
                            Some(acceptor) => {
                                if let Ok(stream) = acceptor.accept(tcp).await {
                                    handle(stream, &requests, &seen, &*script).await;
                                }
                            }
                            None => handle(tcp, &requests, &seen, &*script).await,
                        }
                    });
                }
            })
        };
        Self {
            addr,
            requests,
            seen,
            task,
        }
    }

    pub(crate) fn url(&self, scheme: &str) -> String {
        format!("{scheme}://{}", self.addr)
    }

    pub(crate) fn requests(&self) -> usize {
        self.requests.load(Ordering::SeqCst)
    }

    pub(crate) fn seen(&self) -> Vec<Seen> {
        self.seen.lock().expect("lock").clone()
    }
}

async fn handle<S>(mut stream: S, requests: &AtomicUsize, seen: &Mutex<Vec<Seen>>, script: &Script)
where
    S: AsyncRead + AsyncWrite + Unpin,
{
    let mut buffer = Vec::new();
    let mut chunk = [0_u8; 4096];
    let end = loop {
        if let Some(end) = buffer.windows(4).position(|window| window == b"\r\n\r\n") {
            break end + 4;
        }
        match stream.read(&mut chunk).await {
            Ok(0) | Err(_) => return,
            Ok(read) => buffer.extend_from_slice(&chunk[..read]),
        }
    };
    let head = String::from_utf8_lossy(&buffer[..end - 4]).into_owned();
    let mut request = Seen {
        head,
        body: buffer[end..].to_vec(),
    };
    let length: usize = request
        .header("content-length")
        .and_then(|value| value.parse().ok())
        .unwrap_or(0);
    while request.body.len() < length {
        match stream.read(&mut chunk).await {
            Ok(0) | Err(_) => return,
            Ok(read) => request.body.extend_from_slice(&chunk[..read]),
        }
    }
    let index = requests.fetch_add(1, Ordering::SeqCst);
    seen.lock().expect("lock").push(request.clone());
    match script(index, &request) {
        Answer::Respond(status, headers, body) => {
            let mut response = format!(
                "HTTP/1.1 {status} X\r\nContent-Length: {}\r\nConnection: close\r\n",
                body.len()
            );
            for (name, value) in headers {
                response.push_str(&name);
                response.push_str(": ");
                response.push_str(&value);
                response.push_str("\r\n");
            }
            response.push_str("\r\n");
            response.push_str(&body);
            let _ = stream.write_all(response.as_bytes()).await;
            let _ = stream.shutdown().await;
        }
        Answer::Close => {}
        Answer::Hang => std::future::pending::<()>().await,
    }
}
