//! Runs the game of one match in one task. Only that task changes the state of the game.

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Arc;

use tokio::sync::mpsc;

use crate::protocol::Packet;

/// The most packets that wait for the match task. Join and leave events are never counted or dropped.
pub const INBOX_SIZE: usize = 256;

/// The rule set of one match. Only the match task calls it.
pub trait Game: Send + 'static {
    fn on_join(&mut self, player: u32);
    fn on_leave(&mut self, player: u32);
    fn on_packet(&mut self, player: u32, packet: Packet, recv_at: i64);
}

/// Sends a packet to one player. `recv_at` is the arrival time of the packet that caused the reply, or 0.
pub trait PlayerOutput: Send + Sync {
    fn send(&self, player: u32, packet: &Packet, recv_at: i64);
    /// Drops a packet of the player for the reason and counts one error.
    fn reject(&self, player: u32, reason: &'static str);
}

enum Event {
    Join(u32),
    Leave(u32),
    Packet { player: u32, packet: Packet, recv_at: i64 },
    Stop,
}

/// The handle of a running match. Clone it to share it.
#[derive(Clone)]
pub struct Match {
    inbox: mpsc::UnboundedSender<Event>,
    waiting_packets: Arc<AtomicUsize>,
}

impl Match {
    /// Creates the match and starts its task. Must run inside a tokio runtime.
    pub fn start(game: Box<dyn Game>) -> Match {
        let (inbox, events) = mpsc::unbounded_channel();
        let waiting_packets = Arc::new(AtomicUsize::new(0));
        tokio::spawn(run(game, events, waiting_packets.clone()));
        Match { inbox, waiting_packets }
    }

    /// Queues a packet without waiting. Returns false when the inbox is full or the match has stopped.
    pub fn deliver(&self, player: u32, packet: Packet, recv_at: i64) -> bool {
        if self.waiting_packets.fetch_add(1, Ordering::AcqRel) >= INBOX_SIZE {
            self.waiting_packets.fetch_sub(1, Ordering::AcqRel);
            return false;
        }
        if self.inbox.send(Event::Packet { player, packet, recv_at }).is_err() {
            self.waiting_packets.fetch_sub(1, Ordering::AcqRel);
            return false;
        }
        true
    }

    /// Queues a join event. A join is never lost, even when the inbox is full.
    pub fn join(&self, player: u32) {
        // A closed inbox means that the match has stopped. Nobody needs the event then.
        let _ = self.inbox.send(Event::Join(player));
    }

    pub fn leave(&self, player: u32) {
        let _ = self.inbox.send(Event::Leave(player));
    }

    /// Ends the task after it handles the events that are already queued.
    pub fn stop(&self) {
        let _ = self.inbox.send(Event::Stop);
    }
}

async fn run(mut game: Box<dyn Game>, mut events: mpsc::UnboundedReceiver<Event>, waiting_packets: Arc<AtomicUsize>) {
    while let Some(event) = events.recv().await {
        match event {
            Event::Join(player) => game.on_join(player),
            Event::Leave(player) => game.on_leave(player),
            Event::Packet { player, packet, recv_at } => {
                waiting_packets.fetch_sub(1, Ordering::AcqRel);
                game.on_packet(player, packet, recv_at);
            }
            Event::Stop => return,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::protocol::MessageType;
    use std::sync::Mutex;
    use tokio::sync::oneshot;

    #[derive(Debug, PartialEq)]
    enum Seen {
        Join(u32),
        Packet(u32, u64),
        Leave(u32),
    }

    struct RecordingGame {
        seen: Arc<Mutex<Vec<Seen>>>,
        done: Option<oneshot::Sender<()>>,
    }

    impl Game for RecordingGame {
        fn on_join(&mut self, player: u32) {
            self.seen.lock().unwrap().push(Seen::Join(player));
        }

        fn on_leave(&mut self, player: u32) {
            self.seen.lock().unwrap().push(Seen::Leave(player));
            if let Some(done) = self.done.take() {
                let _ = done.send(());
            }
        }

        fn on_packet(&mut self, player: u32, packet: Packet, _recv_at: i64) {
            self.seen.lock().unwrap().push(Seen::Packet(player, packet.client_time));
        }
    }

    fn ping(client_time: u64) -> Packet {
        Packet::new(MessageType::Ping, client_time, Vec::new())
    }

    #[tokio::test]
    async fn the_task_handles_events_in_the_order_of_arrival() {
        let seen = Arc::new(Mutex::new(Vec::new()));
        let (done, finished) = oneshot::channel();
        let game = RecordingGame { seen: seen.clone(), done: Some(done) };
        let running = Match::start(Box::new(game));
        running.join(1);
        assert!(running.deliver(1, ping(10), 0));
        assert!(running.deliver(1, ping(11), 0));
        running.leave(1);
        running.stop();
        finished.await.unwrap();
        assert_eq!(
            *seen.lock().unwrap(),
            vec![Seen::Join(1), Seen::Packet(1, 10), Seen::Packet(1, 11), Seen::Leave(1)]
        );
    }

    #[tokio::test]
    async fn deliver_returns_false_when_the_inbox_is_full_but_join_still_works() {
        let seen = Arc::new(Mutex::new(Vec::new()));
        let (done, finished) = oneshot::channel();
        let game = RecordingGame { seen: seen.clone(), done: Some(done) };
        let running = Match::start(Box::new(game));
        // The test runtime has one thread. The game task cannot run before the first await, so every packet waits.
        let accepted = (0..INBOX_SIZE as u64 + 50).filter(|time| running.deliver(1, ping(*time), 0)).count();
        assert_eq!(accepted, INBOX_SIZE);
        running.join(2);
        running.leave(2);
        running.stop();
        finished.await.unwrap();
        let seen = seen.lock().unwrap();
        assert_eq!(seen.len(), accepted + 2);
        assert_eq!(seen[accepted], Seen::Join(2));
    }

    #[tokio::test]
    async fn deliver_after_stop_returns_false() {
        let seen = Arc::new(Mutex::new(Vec::new()));
        let running = Match::start(Box::new(RecordingGame { seen, done: None }));
        running.stop();
        for _ in 0..100 {
            tokio::task::yield_now().await;
        }
        assert!(!running.deliver(1, ping(1), 0));
    }
}
