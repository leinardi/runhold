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
//! The remote syslog sink (`sink_syslog.go`): one RFC 3164 line per event, over UDP or TCP.
//!
//! The connection is taken out of its slot for each write and put back only after a write that
//! succeeded, so a delivery cut by the close or the timeout drops it, which closes it, and the next
//! delivery redials (decision 8 of the M4 plan).

use std::fmt;
use std::sync::Arc;

use clock::Clock;
use jiff::tz::TimeZone;
use runhold_protocol::go_json;
use tokio::io::AsyncWriteExt as _;
use tokio::net::{TcpStream, UdpSocket};
use tokio::sync::Mutex;

use super::{Delivery, DeliveryError, Sink};
use crate::audit::{Event, SinkPayload};

/// The tag every line carries (`syslogTag`).
const TAG: &str = "runhold-audit";

/// `<30>`: facility 3 (daemon) and severity 6 (info), `3*8 + 6`.
const PRIORITY: u8 = 30;

/// Where the hostname is read, as Go's `os.Hostname` reads it on Linux.
const HOSTNAME_FILE: &str = "/proc/sys/kernel/hostname";

/// The transport.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Network {
    /// One datagram per event.
    Udp,
    /// One newline-terminated line per event, on a kept connection.
    Tcp,
}

impl Network {
    const fn as_str(self) -> &'static str {
        match self {
            Self::Udp => "udp",
            Self::Tcp => "tcp",
        }
    }
}

/// Why a syslog address was refused (`parseSyslogAddress`).
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum AddressError {
    /// No `://`, or nothing after it.
    #[error(
        "audit syslog sink: address {0:?} must be of the form udp://host:port or tcp://host:port"
    )]
    Form(String),
    /// A scheme other than `udp` and `tcp`.
    #[error("audit syslog sink: address {0:?}: scheme must be udp or tcp")]
    Scheme(String),
}

/// The transport and the `host:port` of `address` (`parseSyslogAddress`).
///
/// # Errors
///
/// `AddressError` for anything but `udp://host:port` or `tcp://host:port`.
pub fn parse_syslog_address(address: &str) -> Result<(Network, String), AddressError> {
    let Some((scheme, remainder)) = address
        .split_once("://")
        .filter(|(_, remainder)| !remainder.is_empty())
    else {
        return Err(AddressError::Form(address.to_owned()));
    };
    match scheme {
        "udp" => Ok((Network::Udp, remainder.to_owned())),
        "tcp" => Ok((Network::Tcp, remainder.to_owned())),
        _ => Err(AddressError::Scheme(address.to_owned())),
    }
}

/// A live connection.
#[derive(Debug)]
enum Connection {
    Udp(UdpSocket),
    Tcp(TcpStream),
}

/// The remote syslog sink (`syslogSink`).
pub struct SyslogSink {
    network: Network,
    remote: String,
    target: String,
    hostname: String,
    clock: Arc<dyn Clock>,
    connection: Mutex<Option<Connection>>,
}

impl fmt::Debug for SyslogSink {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("SyslogSink")
            .field("target", &self.target)
            .finish_non_exhaustive()
    }
}

impl SyslogSink {
    /// A sink for `address`, stamping its lines with `clock` (`newSyslogSink`). It dials on the
    /// first delivery.
    ///
    /// # Errors
    ///
    /// `AddressError` for an address of the wrong form.
    pub fn new(address: &str, clock: Arc<dyn Clock>) -> Result<Self, AddressError> {
        let (network, remote) = parse_syslog_address(address)?;
        Ok(Self {
            target: format!("{}://{remote}", network.as_str()),
            network,
            remote,
            hostname: hostname(),
            clock,
            connection: Mutex::new(None),
        })
    }

    /// One line: `<30>Jan _2 15:04:05 host runhold-audit: {json}`, in the local time zone, with
    /// a newline over TCP (`format`).
    fn format(&self, body: &str) -> String {
        let stamp = self
            .clock
            .now()
            .to_zoned_datetime(TimeZone::system())
            .strftime("%b %e %H:%M:%S")
            .to_string();
        let mut line = format!("<{PRIORITY}>{stamp} {} {TAG}: {body}", self.hostname);
        if self.network == Network::Tcp {
            line.push('\n');
        }
        line
    }

    /// Whether a connection is kept for the next delivery.
    #[cfg(test)]
    pub(crate) fn has_connection(&self) -> bool {
        self.connection
            .try_lock()
            .is_ok_and(|connection| connection.is_some())
    }

    async fn dial(&self) -> Result<Connection, DeliveryError> {
        let dialed = match self.network {
            Network::Tcp => TcpStream::connect(&self.remote).await.map(Connection::Tcp),
            Network::Udp => dial_udp(&self.remote).await.map(Connection::Udp),
        };
        dialed.map_err(|error| DeliveryError(format!("dial syslog {}: {error}", self.target)))
    }

    async fn write(&self, line: &str) -> Result<(), DeliveryError> {
        let mut slot = self.connection.lock().await;
        let mut connection = match slot.take() {
            Some(connection) => connection,
            None => self.dial().await?,
        };
        let written = match &mut connection {
            Connection::Tcp(stream) => stream.write_all(line.as_bytes()).await,
            Connection::Udp(socket) => match socket.send(line.as_bytes()).await {
                Ok(sent) if sent == line.len() => Ok(()),
                Ok(sent) => Err(std::io::Error::other(format!(
                    "short write: wrote {sent} of {} bytes",
                    line.len()
                ))),
                Err(error) => Err(error),
            },
        };
        match written {
            Ok(()) => {
                *slot = Some(connection);
                Ok(())
            }
            // The connection is dropped, which closes it; the next delivery redials.
            Err(error) => Err(DeliveryError(format!(
                "write audit syslog {}: {error}",
                self.target
            ))),
        }
    }
}

impl Sink for SyslogSink {
    fn name(&self) -> &'static str {
        "syslog"
    }

    fn target(&self) -> &str {
        &self.target
    }

    fn deliver<'a>(&'a self, event: &'a Event) -> Delivery<'a> {
        Box::pin(async move {
            let body = go_json::to_string(&SinkPayload::new(event))
                .map_err(|error| DeliveryError(format!("marshal audit syslog payload: {error}")))?;
            self.write(&self.format(&body)).await
        })
    }

    fn timed_out(&self) -> DeliveryError {
        DeliveryError(format!("write audit syslog {}: i/o timeout", self.target))
    }
}

/// A UDP socket connected to `remote`'s first address, as Go's `Dial("udp", …)`.
async fn dial_udp(remote: &str) -> std::io::Result<UdpSocket> {
    let address = tokio::net::lookup_host(remote)
        .await?
        .next()
        .ok_or_else(|| std::io::Error::other(format!("lookup {remote}: no such host")))?;
    let local = if address.is_ipv4() {
        "0.0.0.0:0"
    } else {
        "[::]:0"
    };
    let socket = UdpSocket::bind(local).await?;
    socket.connect(address).await?;
    Ok(socket)
}

/// The host's name as Go's `os.Hostname` reads it, or `runhold` when it cannot be read.
fn hostname() -> String {
    std::fs::read_to_string(HOSTNAME_FILE)
        .ok()
        .map(|name| name.strip_suffix('\n').unwrap_or(&name).to_owned())
        .filter(|name| !name.is_empty())
        .unwrap_or_else(|| "runhold".to_owned())
}
