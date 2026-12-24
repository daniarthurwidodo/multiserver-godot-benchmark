//! Moves bytes over UDP and WebSocket. It knows nothing about sessions.

mod udp;
mod ws;

use std::io;
use std::net::SocketAddr;
use std::sync::{Arc, OnceLock};
use std::time::Instant;

pub use udp::UdpServer;
pub use ws::WsServer;

static EPOCH: OnceLock<Instant> = OnceLock::new();

/// Returns monotonic nanoseconds, never 0. Use it to stamp the arrival of a packet.
/// The value 0 means "no time" in the layers above.
pub fn now() -> i64 {
    let elapsed = EPOCH.get_or_init(Instant::now).elapsed();
    i64::try_from(elapsed.as_nanos()).unwrap_or(i64::MAX).max(1)
}

/// One remote peer. A UDP peer is an address. A WebSocket peer is a connection.
pub trait Conn: Send + Sync {
    fn remote(&self) -> SocketAddr;
    /// True when the link can lose or repeat packets. The session layer adds reliability for such a link.
    fn is_lossy(&self) -> bool;
    /// Queues or writes one packet. It never waits.
    fn send(&self, data: Vec<u8>) -> io::Result<()>;
    fn close(&self);
}

/// Receives what the transports read. It must not keep `data` after it returns.
pub trait Handler: Send + Sync {
    fn on_packet(&self, from: &Arc<dyn Conn>, data: &[u8], recv_at: i64);
    fn on_invalid(&self, from: &Arc<dyn Conn>);
    fn on_close(&self, from: &Arc<dyn Conn>);
}

/// Reads an address such as ":9000" (all IPv4 interfaces) or "127.0.0.1:9000".
pub fn parse_listen_address(text: &str) -> io::Result<SocketAddr> {
    let full = if text.starts_with(':') { format!("0.0.0.0{text}") } else { text.to_string() };
    full.parse().map_err(|error| io::Error::new(io::ErrorKind::InvalidInput, format!("address {text:?}: {error}")))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn now_grows_and_is_never_zero() {
        let first = now();
        let second = now();
        assert!(first >= 1 && second >= first);
    }

    #[test]
    fn listen_address_accepts_a_bare_port() {
        assert_eq!(parse_listen_address(":9000").unwrap().to_string(), "0.0.0.0:9000");
        assert_eq!(parse_listen_address("127.0.0.1:9001").unwrap().to_string(), "127.0.0.1:9001");
        assert!(parse_listen_address("nonsense").is_err());
    }
}
