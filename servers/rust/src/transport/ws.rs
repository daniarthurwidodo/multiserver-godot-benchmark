use std::io;
use std::net::SocketAddr;
use std::sync::Arc;
use std::time::Duration;

use futures_util::{SinkExt, StreamExt};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::{mpsc, watch, Notify};
use tokio::time::{sleep, timeout, Instant};
use tokio_tungstenite::tungstenite::handshake::server::{ErrorResponse, Request, Response};
use tokio_tungstenite::tungstenite::http::StatusCode;
use tokio_tungstenite::tungstenite::protocol::WebSocketConfig;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::{accept_hdr_async_with_config, WebSocketStream};

use crate::transport::{now, parse_listen_address, Conn, Handler};
use crate::applog;
use crate::protocol::MAX_PACKET_BYTES;

const PATH_WEBSOCKET: &str = "/ws";
// The request line of GET /healthz. The server peeks at it to tell a health check from a WebSocket handshake.
const HEALTH_REQUEST_PREFIX: &[u8] = b"GET /healthz";
const HEALTH_RESPONSE: &[u8] = b"HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n";
const HEADER_END: &[u8] = b"\r\n\r\n";
const MAX_HEALTH_REQUEST_BYTES: usize = 8192;
const PEEK_RETRY_DELAY: Duration = Duration::from_millis(1);
const READ_HEADER_TIMEOUT: Duration = Duration::from_secs(10);
const IDLE_READ_TIMEOUT: Duration = Duration::from_secs(30);
const IDLE_RESET_MIN_GAP: Duration = Duration::from_secs(1);
const ACCEPT_RETRY_DELAY: Duration = Duration::from_millis(10);
// One byte more than the maximum packet: a frame of exactly 1,201 bytes reaches the decoder, which rejects it
// and keeps the connection (as the Go server does). A larger frame closes the connection.
const MAX_FRAME_BYTES: usize = MAX_PACKET_BYTES + 1;
const WRITE_QUEUE_PACKETS: usize = 1024;
const MAX_WRITE_BATCH: usize = 64;

struct WsPeer {
    remote: SocketAddr,
    outgoing: mpsc::Sender<Vec<u8>>,
    closed: Notify,
}

impl Conn for WsPeer {
    fn remote(&self) -> SocketAddr {
        self.remote
    }

    fn is_lossy(&self) -> bool {
        false
    }

    fn send(&self, data: Vec<u8>) -> io::Result<()> {
        self.outgoing.try_send(data).map_err(|error| match error {
            mpsc::error::TrySendError::Full(_) => io::Error::new(io::ErrorKind::WouldBlock, "write queue full"),
            mpsc::error::TrySendError::Closed(_) => io::Error::new(io::ErrorKind::BrokenPipe, "connection closed"),
        })
    }

    fn close(&self) {
        self.closed.notify_one();
    }
}

pub struct WsServer {
    listener: TcpListener,
    handler: Arc<dyn Handler>,
}

impl WsServer {
    /// Must run inside a tokio runtime.
    pub async fn listen(address: &str, handler: Arc<dyn Handler>) -> io::Result<WsServer> {
        let listener = TcpListener::bind(parse_listen_address(address)?).await?;
        Ok(WsServer { listener, handler })
    }

    pub fn local_addr(&self) -> io::Result<SocketAddr> {
        self.listener.local_addr()
    }

    /// Accepts connections until shutdown. Each connection runs in its own task.
    pub async fn serve(self, mut shutdown: watch::Receiver<bool>) {
        loop {
            let accepted = tokio::select! {
                _ = shutdown.changed() => return,
                accepted = self.listener.accept() => accepted,
            };
            match accepted {
                Ok((stream, remote)) => {
                    tokio::spawn(handle_connection(stream, remote, self.handler.clone(), shutdown.clone()));
                }
                Err(error) => {
                    applog::warn("accept failed", vec![("error", error.to_string().into())]);
                    sleep(ACCEPT_RETRY_DELAY).await;
                }
            }
        }
    }
}

async fn handle_connection(stream: TcpStream, remote: SocketAddr, handler: Arc<dyn Handler>, shutdown: watch::Receiver<bool>) {
    if let Err(error) = stream.set_nodelay(true) {
        applog::debug("set TCP_NODELAY failed", vec![("error", error.to_string().into())]);
    }
    match timeout(READ_HEADER_TIMEOUT, is_health_request(&stream)).await {
        Ok(Ok(true)) => answer_health_request(stream).await,
        Ok(Ok(false)) => serve_websocket(stream, remote, handler, shutdown).await,
        Ok(Err(_)) | Err(_) => {}
    }
}

/// Peeks at the start of the request without reading it.
async fn is_health_request(stream: &TcpStream) -> io::Result<bool> {
    let mut start = [0u8; HEALTH_REQUEST_PREFIX.len()];
    loop {
        let size = stream.peek(&mut start).await?;
        if size == 0 || !HEALTH_REQUEST_PREFIX.starts_with(&start[..size]) {
            return Ok(false);
        }
        if size == HEALTH_REQUEST_PREFIX.len() {
            return Ok(true);
        }
        sleep(PEEK_RETRY_DELAY).await;
    }
}

async fn answer_health_request(mut stream: TcpStream) {
    let answered = timeout(READ_HEADER_TIMEOUT, async {
        read_request_head(&mut stream).await?;
        stream.write_all(HEALTH_RESPONSE).await?;
        stream.shutdown().await
    })
    .await;
    if !matches!(answered, Ok(Ok(()))) {
        applog::debug("health check failed", Vec::new());
    }
}

async fn read_request_head(stream: &mut TcpStream) -> io::Result<()> {
    let mut head: Vec<u8> = Vec::new();
    let mut chunk = [0u8; 512];
    while !head.windows(HEADER_END.len()).any(|window| window == HEADER_END) {
        if head.len() > MAX_HEALTH_REQUEST_BYTES {
            return Err(io::Error::new(io::ErrorKind::InvalidData, "request head too large"));
        }
        let size = stream.read(&mut chunk).await?;
        if size == 0 {
            return Err(io::ErrorKind::UnexpectedEof.into());
        }
        head.extend_from_slice(&chunk[..size]);
    }
    Ok(())
}

fn accept_only_websocket_path(request: &Request, response: Response) -> Result<Response, ErrorResponse> {
    if request.uri().path() == PATH_WEBSOCKET {
        return Ok(response);
    }
    let mut not_found = ErrorResponse::new(None);
    *not_found.status_mut() = StatusCode::NOT_FOUND;
    Err(not_found)
}

async fn serve_websocket(stream: TcpStream, remote: SocketAddr, handler: Arc<dyn Handler>, shutdown: watch::Receiver<bool>) {
    let config = WebSocketConfig::default().max_message_size(Some(MAX_FRAME_BYTES)).max_frame_size(Some(MAX_FRAME_BYTES));
    let handshake = accept_hdr_async_with_config(stream, accept_only_websocket_path, Some(config));
    let Ok(Ok(socket)) = timeout(READ_HEADER_TIMEOUT, handshake).await else {
        return;
    };
    let (outgoing, queue) = mpsc::channel(WRITE_QUEUE_PACKETS);
    let peer = Arc::new(WsPeer { remote, outgoing, closed: Notify::new() });
    let conn: Arc<dyn Conn> = peer.clone();
    run_connection(socket, &peer, &conn, queue, &handler, shutdown).await;
    handler.on_close(&conn);
}

/// Reads frames and writes queued packets until the peer, the server or the session layer closes the connection.
async fn run_connection(
    mut socket: WebSocketStream<TcpStream>,
    peer: &WsPeer,
    conn: &Arc<dyn Conn>,
    mut queue: mpsc::Receiver<Vec<u8>>,
    handler: &Arc<dyn Handler>,
    mut shutdown: watch::Receiver<bool>,
) {
    let idle = sleep(IDLE_READ_TIMEOUT);
    tokio::pin!(idle);
    let mut last_idle_reset = Instant::now();
    loop {
        tokio::select! {
            _ = shutdown.changed() => return,
            _ = peer.closed.notified() => return,
            _ = &mut idle => return,
            packet = queue.recv() => {
                let Some(packet) = packet else { return };
                if write_batch(&mut socket, packet, &mut queue).await.is_err() {
                    return;
                }
            }
            frame = socket.next() => {
                let Some(Ok(message)) = frame else { return };
                let received_at = now();
                if !handle_message(handler, conn, message, received_at) {
                    return;
                }
                if last_idle_reset.elapsed() >= IDLE_RESET_MIN_GAP {
                    last_idle_reset = Instant::now();
                    idle.as_mut().reset(last_idle_reset + IDLE_READ_TIMEOUT);
                }
            }
        }
    }
}

/// Returns false when the connection must close. A text frame is an invalid packet: it counts one error and the connection stays.
fn handle_message(handler: &Arc<dyn Handler>, conn: &Arc<dyn Conn>, message: Message, received_at: i64) -> bool {
    match message {
        Message::Binary(data) => {
            handler.on_packet(conn, &data, received_at);
            true
        }
        Message::Text(_) => {
            handler.on_invalid(conn);
            true
        }
        Message::Ping(_) | Message::Pong(_) | Message::Frame(_) => true,
        Message::Close(_) => false,
    }
}

/// Writes the packet and the packets that wait behind it with one flush.
async fn write_batch(
    socket: &mut WebSocketStream<TcpStream>,
    first: Vec<u8>,
    queue: &mut mpsc::Receiver<Vec<u8>>,
) -> Result<(), tokio_tungstenite::tungstenite::Error> {
    socket.feed(Message::Binary(first.into())).await?;
    for _ in 1..MAX_WRITE_BATCH {
        let Ok(next) = queue.try_recv() else { break };
        socket.feed(Message::Binary(next.into())).await?;
    }
    socket.flush().await
}
