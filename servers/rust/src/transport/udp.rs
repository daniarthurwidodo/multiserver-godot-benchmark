use std::io;
use std::net::SocketAddr;
use std::sync::Arc;
use std::time::Duration;

use socket2::{Domain, Protocol, Socket, Type};
use tokio::net::UdpSocket;
use tokio::sync::watch;

use crate::transport::{now, parse_listen_address, Conn, Handler};
use crate::applog;
use crate::protocol::MAX_PACKET_BYTES;

const SOCKET_BUFFER_BYTES: usize = 4 << 20;
const READ_RETRY_DELAY: Duration = Duration::from_millis(10);

struct UdpPeer {
    socket: Arc<UdpSocket>,
    remote: SocketAddr,
}

impl Conn for UdpPeer {
    fn remote(&self) -> SocketAddr {
        self.remote
    }

    fn is_lossy(&self) -> bool {
        true
    }

    fn send(&self, data: Vec<u8>) -> io::Result<()> {
        self.socket.try_send_to(&data, self.remote).map(|_| ())
    }

    fn close(&self) {}
}

pub struct UdpServer {
    socket: Arc<UdpSocket>,
    handler: Arc<dyn Handler>,
}

impl UdpServer {
    /// Must run inside a tokio runtime.
    pub fn listen(address: &str, handler: Arc<dyn Handler>) -> io::Result<UdpServer> {
        let address = parse_listen_address(address)?;
        let socket = Socket::new(Domain::for_address(address), Type::DGRAM, Some(Protocol::UDP))?;
        warn_on_error("set UDP read buffer failed", socket.set_recv_buffer_size(SOCKET_BUFFER_BYTES));
        warn_on_error("set UDP write buffer failed", socket.set_send_buffer_size(SOCKET_BUFFER_BYTES));
        socket.bind(&address.into())?;
        socket.set_nonblocking(true)?;
        let socket = UdpSocket::from_std(socket.into())?;
        Ok(UdpServer { socket: Arc::new(socket), handler })
    }

    pub fn local_addr(&self) -> io::Result<SocketAddr> {
        self.socket.local_addr()
    }

    /// Reads datagrams until shutdown. One byte more than the maximum lets the decoder see an oversize packet.
    pub async fn serve(self, mut shutdown: watch::Receiver<bool>) {
        let mut buffer = vec![0u8; MAX_PACKET_BYTES + 1];
        loop {
            let received = tokio::select! {
                _ = shutdown.changed() => return,
                received = self.socket.recv_from(&mut buffer) => received,
            };
            match received {
                Ok((size, remote)) => {
                    let received_at = now();
                    let peer: Arc<dyn Conn> = Arc::new(UdpPeer { socket: self.socket.clone(), remote });
                    self.handler.on_packet(&peer, &buffer[..size], received_at);
                }
                Err(error) => {
                    applog::warn("UDP read failed", vec![("error", error.to_string().into())]);
                    tokio::time::sleep(READ_RETRY_DELAY).await;
                }
            }
        }
    }
}

fn warn_on_error(message: &str, result: io::Result<()>) {
    if let Err(error) = result {
        applog::warn(message, vec![("error", error.to_string().into())]);
    }
}
