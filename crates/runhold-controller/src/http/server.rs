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
 * Adapted from bitgauge/src/server/http.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 * Adapted from bitgauge/src/server/listen.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The controller's settings for service-kit's HTTP/1 server, its listener, and its place in the
//! shutdown sequence (`server.go`'s `http.Server`, `ListenAndServe` and `Shutdown`).
//!
//! The deadlines are difference 7: the head has 5 s (Go's `ReadHeaderTimeout`), which also closes
//! an idle keep-alive connection after 5 s where Go waited 2 min; a body a route reads has the
//! body reader's own deadline ([`super::body::DEADLINE`]) where Go's 30 s `ReadTimeout` covered
//! the whole request; and a response may stall 30 s without a byte leaving, where Go's
//! `WriteTimeout` bounded the whole response. No status changes.

use std::io;
use std::net::{IpAddr, Ipv4Addr, Ipv6Addr, SocketAddr, SocketAddrV6};
use std::sync::Arc;
use std::time::Duration;

use service_kit::http::{Lifecycle, Outcome, ServerConfig};
use socket2::{Domain, Protocol, Socket, Type};
use tokio::net::TcpListener;
use tokio::sync::watch;
use tokio::time::{Instant, timeout_at};

use crate::shutdown::StepError;

mod edge;
#[cfg(test)]
pub(crate) mod tests;

/// How long a client may take to send a request's head, an idle keep-alive connection's wait for
/// its next request included (Go's `ReadHeaderTimeout`).
pub const HEAD_TIMEOUT: Duration = Duration::from_secs(5);

/// How long a write may wait without a byte leaving before the connection is closed.
pub const WRITE_STALL: Duration = Duration::from_secs(30);

/// The most headers a request may carry; hyper answers more with 431.
pub const MAX_HEADERS: usize = 100;

/// The largest request head, start line included; hyper answers a larger one with 431.
pub const MAX_HEADER_SIZE: usize = 16 * 1024;

/// The listen backlog; the kernel caps it at `net.core.somaxconn`, as it capped Go's.
const BACKLOG: i32 = 65_535;

/// The server's settings: the head and write-stall deadlines, the header limits and upgrades for
/// WebSocket handshakes. `drain` is service-kit's own bound after `stop`; the shutdown sequence cuts
/// sooner when its deadline comes first ([`HttpServer::shutdown`]).
#[must_use]
pub fn config(drain: Duration) -> ServerConfig {
    ServerConfig::new(HEAD_TIMEOUT, WRITE_STALL, drain)
        .max_headers(MAX_HEADERS)
        .max_header_size(MAX_HEADER_SIZE)
        .with_upgrades()
}

/// Why the listener could not be opened, in Go's `net.Listen` words around the OS's.
#[derive(Debug, thiserror::Error)]
pub enum ListenError {
    /// `server.addr` is not host:port, or its port is not one.
    #[error("listen tcp: address {0}: {1}")]
    Address(String, &'static str),
    /// A port name neither `/etc/services` nor Go's table knows.
    #[error("listen tcp: lookup tcp/{0}: unknown port")]
    UnknownPort(String),
    /// A host name that does not resolve.
    #[error("listen tcp: lookup {0}: no such host")]
    Lookup(String),
    /// The socket could not be opened, bound or listened on.
    #[error("listen tcp {addr}: {op}: {}", errno_text(.error))]
    Socket {
        /// The address, as Go prints it.
        addr: String,
        /// The call that failed.
        op: &'static str,
        /// Why.
        error: io::Error,
    },
}

/// An OS error as Go's `syscall.Errno` prints it: the C library's text, lowercase, without
/// Rust's ` (os error N)`.
pub(crate) fn errno_text(error: &io::Error) -> String {
    let text = error.to_string();
    let text = text
        .rsplit_once(" (os error ")
        .map_or(text.as_str(), |(message, _)| message);
    let mut characters = text.chars();
    characters.next().map_or_else(String::new, |first| {
        first.to_lowercase().chain(characters).collect()
    })
}

/// `server.addr` split as `net.SplitHostPort` splits it: the host (brackets removed) and the
/// port, or Go's reason.
fn split_host_port(addr: &str) -> Result<(&str, &str), &'static str> {
    const MISSING_PORT: &str = "missing port in address";
    const TOO_MANY_COLONS: &str = "too many colons in address";
    let colon = addr.rfind(':').ok_or(MISSING_PORT)?;
    let (host, after_host) = if addr.starts_with('[') {
        let end = addr.find(']').ok_or("missing ']' in address")?;
        if end + 1 == addr.len() {
            return Err(MISSING_PORT);
        }
        if end + 1 != colon {
            return Err(if addr.as_bytes().get(end + 1) == Some(&b':') {
                TOO_MANY_COLONS
            } else {
                MISSING_PORT
            });
        }
        (&addr[1..end], end + 1)
    } else {
        let host = &addr[..colon];
        if host.contains(':') {
            return Err(TOO_MANY_COLONS);
        }
        (host, 0)
    };
    let opening_from = usize::from(addr.starts_with('['));
    if addr[opening_from..].contains('[') {
        return Err("unexpected '[' in address");
    }
    if addr[after_host..].contains(']') {
        return Err("unexpected ']' in address");
    }
    Ok((host, &addr[colon + 1..]))
}

/// The ports Go's resolver knows without `/etc/services` (`net`'s `services` table, TCP).
const GO_TCP_SERVICES: [(&str, u16); 14] = [
    ("ftp", 21),
    ("ftps", 990),
    ("gopher", 70),
    ("http", 80),
    ("https", 443),
    ("imap2", 143),
    ("imap3", 220),
    ("imaps", 993),
    ("pop3", 110),
    ("pop3s", 995),
    ("smtp", 25),
    ("submissions", 465),
    ("ssh", 22),
    ("telnet", 23),
];

/// A port as `net.LookupPort("tcp", …)` reads it: empty is 0, digits a number up to 65535, else
/// a service name from `/etc/services`, then from Go's own table, case-insensitively.
fn port_number(port: &str) -> Result<u16, ListenError> {
    if port.is_empty() {
        return Ok(0);
    }
    if port.bytes().all(|byte| byte.is_ascii_digit()) {
        return port
            .parse()
            .map_err(|_| ListenError::Address(port.to_owned(), "invalid port"));
    }
    let name = port.to_ascii_lowercase();
    let from_file = std::fs::read_to_string("/etc/services")
        .ok()
        .and_then(|services| {
            services.lines().find_map(|line| {
                let line = line.split('#').next().unwrap_or_default();
                let mut fields = line.split_whitespace();
                let service = fields.next()?;
                let (number, protocol) = fields.next()?.split_once('/')?;
                let named = service == name || fields.any(|alias| alias == name);
                (named && protocol == "tcp")
                    .then(|| number.parse().ok())
                    .flatten()
            })
        });
    from_file
        .or_else(|| {
            GO_TCP_SERVICES
                .iter()
                .find_map(|(service, number)| (*service == name).then_some(*number))
        })
        .ok_or_else(|| ListenError::UnknownPort(port.to_owned()))
}

/// The index of the interface an IPv6 zone names, else the zone as a number, else 0, which the
/// bind then refuses (Go's `zoneCache`).
fn zone_index(zone: &str) -> u32 {
    std::fs::read_to_string(format!("/sys/class/net/{zone}/ifindex"))
        .ok()
        .and_then(|index| index.trim().parse().ok())
        .or_else(|| zone.parse().ok())
        .unwrap_or(0)
}

/// One address to bind, and how Go names it in an error.
#[derive(Debug, Clone, PartialEq, Eq)]
struct Candidate {
    address: SocketAddr,
    shown: String,
}

/// The addresses `addr` binds, in the order they are tried: a wildcard (an empty host, `0.0.0.0`,
/// `::`, `::ffff:0.0.0.0`) on `[::]` dual stack then `0.0.0.0`; an IPv4-mapped address as IPv4;
/// an IPv6 zone by its interface; a host name through the resolver, its first IPv4 address
/// preferred, as Go's `Listen` takes it.
async fn addresses(addr: &str) -> Result<Vec<Candidate>, ListenError> {
    let (host, port_text) =
        split_host_port(addr).map_err(|detail| ListenError::Address(addr.to_owned(), detail))?;
    let port = port_number(port_text)?;
    let wildcard = |shown: String| {
        [
            SocketAddr::from((Ipv6Addr::UNSPECIFIED, port)),
            SocketAddr::from((Ipv4Addr::UNSPECIFIED, port)),
        ]
        .into_iter()
        .map(|address| Candidate {
            address,
            shown: shown.clone(),
        })
        .collect()
    };
    if host.is_empty() {
        return Ok(wildcard(format!(":{port}")));
    }
    let (literal, zone) = match host.split_once('%') {
        Some((literal, zone)) => (literal, Some(zone)),
        None => (host, None),
    };
    if let Ok(ip) = literal.parse::<IpAddr>() {
        let canonical = ip.to_canonical();
        let shown = match (canonical, zone) {
            (IpAddr::V6(v6), Some(zone)) => format!("[{v6}%{zone}]:{port}"),
            (IpAddr::V6(v6), None) => format!("[{v6}]:{port}"),
            (IpAddr::V4(v4), _) => format!("{v4}:{port}"),
        };
        if canonical.is_unspecified() {
            return Ok(wildcard(shown));
        }
        let address = match (canonical, zone) {
            (IpAddr::V6(v6), Some(zone)) => {
                SocketAddr::V6(SocketAddrV6::new(v6, port, 0, zone_index(zone)))
            }
            (ip, _) => SocketAddr::new(ip, port),
        };
        return Ok(vec![Candidate { address, shown }]);
    }
    let lookup = || ListenError::Lookup(host.to_owned());
    let resolved: Vec<SocketAddr> = tokio::net::lookup_host((host, port))
        .await
        .map_err(|_| lookup())?
        .collect();
    let address = resolved
        .iter()
        .find(|candidate| candidate.is_ipv4())
        .or_else(|| resolved.first())
        .copied()
        .ok_or_else(lookup)?;
    Ok(vec![Candidate {
        address,
        shown: address.to_string(),
    }])
}

/// Binds `server.addr` as Go's `net.Listen("tcp", addr)` binds it: each of its addresses until
/// one binds, a wildcard falling back to IPv4 unless its port is taken, `SO_REUSEADDR` set.
/// Call it inside the runtime.
///
/// # Errors
///
/// [`ListenError`] naming the address and why.
pub async fn listen(addr: &str) -> Result<TcpListener, ListenError> {
    let mut failure = None;
    for candidate in addresses(addr).await? {
        match bind(candidate.address) {
            Ok(listener) => return Ok(listener),
            Err((op, error)) => {
                let in_use = error.kind() == io::ErrorKind::AddrInUse;
                let error = ListenError::Socket {
                    addr: candidate.shown,
                    op,
                    error,
                };
                if in_use {
                    return Err(error);
                }
                failure = Some(error);
            }
        }
    }
    Err(failure.unwrap_or_else(|| ListenError::Lookup(addr.to_owned())))
}

/// Opens, binds and listens on one address; the call that failed names the error.
fn bind(address: SocketAddr) -> Result<TcpListener, (&'static str, io::Error)> {
    let socket = Socket::new(
        Domain::for_address(address),
        Type::STREAM,
        Some(Protocol::TCP),
    )
    .map_err(|error| ("socket", error))?;
    let options = || -> io::Result<()> {
        if address.is_ipv6() {
            // Dual stack whatever net.ipv6.bindv6only says, as Go sets it.
            socket.set_only_v6(false)?;
        }
        socket.set_reuse_address(true)?;
        socket.set_nonblocking(true)
    };
    options().map_err(|error| ("setsockopt", error))?;
    socket
        .bind(&address.into())
        .map_err(|error| ("bind", error))?;
    socket.listen(BACKLOG).map_err(|error| ("listen", error))?;
    TcpListener::from_std(socket.into()).map_err(|error| ("listen", error))
}

/// How the server stopped serving on its own, which only a listener failure does.
#[derive(Debug, Clone, thiserror::Error)]
#[error("accept: {0}")]
pub struct ServeError(Arc<io::Error>);

/// How `serve` ended.
#[derive(Debug, Clone)]
enum Ended {
    /// After a stop: drained, or cut at service-kit's own deadline.
    Stopped,
    /// The listener failed.
    Failed(ServeError),
}

/// The running server: its lifecycle, and how service-kit's `serve` ended once it has.
#[derive(Debug)]
pub struct HttpServer {
    lifecycle: Lifecycle,
    ended: watch::Receiver<Option<Ended>>,
}

impl HttpServer {
    /// Serves `router` on `listener` with `config` until [`HttpServer::shutdown`], behind
    /// what `net/http` answers itself before any handler (`edge`).
    #[must_use]
    pub fn start(listener: TcpListener, router: axum::Router, config: ServerConfig) -> Self {
        let router = router.layer(axum::middleware::from_fn(edge::layer));
        let lifecycle = Lifecycle::new();
        let (sender, ended) = watch::channel(None);
        let serving = lifecycle.clone();
        tokio::spawn(async move {
            let end = match service_kit::http::serve(listener, router, config, &serving).await {
                Outcome::Drained | Outcome::DeadlineExceeded => Ended::Stopped,
                Outcome::ListenerFailed(error) => Ended::Failed(ServeError(Arc::new(error))),
            };
            let _ = sender.send(Some(end));
        });
        Self { lifecycle, ended }
    }

    /// Resolves when the listener failed and the server stopped on its own, with the error;
    /// never after a shutdown.
    pub async fn failed(&self) -> ServeError {
        let mut ended = self.ended.clone();
        loop {
            if let Some(Ended::Failed(error)) = &*ended.borrow_and_update() {
                return error.clone();
            }
            if ended.changed().await.is_err() {
                return std::future::pending().await;
            }
        }
    }

    /// Go's `Shutdown`: no new connection, an idle one closed at once, a request in flight
    /// finished, until `deadline`; then every connection still open is cut. An upgraded socket
    /// is not this server's (see [`super::upgrade`]).
    ///
    /// # Errors
    ///
    /// [`StepError::TimedOut`] when connections were still open at `deadline`.
    pub async fn shutdown(&self, deadline: Instant) -> Result<(), StepError> {
        self.lifecycle.stop();
        let mut cut = CutOnDrop {
            lifecycle: &self.lifecycle,
            armed: true,
        };
        let mut ended = self.ended.clone();
        if timeout_at(deadline, ended.wait_for(Option::is_some))
            .await
            .is_ok()
        {
            cut.armed = false;
            Ok(())
        } else {
            Err(StepError::TimedOut)
        }
    }
}

/// Cuts every connection when dropped armed: when the shutdown step ends at its deadline, or is
/// dropped there by the sequence.
struct CutOnDrop<'lifecycle> {
    lifecycle: &'lifecycle Lifecycle,
    armed: bool,
}

impl Drop for CutOnDrop<'_> {
    fn drop(&mut self) {
        if self.armed {
            self.lifecycle.cut_token().cancel();
        }
    }
}
