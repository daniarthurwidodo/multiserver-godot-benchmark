use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Mutex;

use tokio::sync::mpsc;

use super::*;
use crate::protocol::MessageType;

const PLAYERS_PER_MATCH: usize = 3;

#[derive(Debug, PartialEq)]
enum Seen {
    Join(usize, u32),
    Packet(usize, u32),
    Leave(usize, u32),
}

struct RecordingGame {
    match_number: usize,
    seen: Arc<Mutex<Vec<Seen>>>,
    notify: mpsc::UnboundedSender<()>,
}

impl Game for RecordingGame {
    fn on_join(&mut self, player: u32) {
        self.seen.lock().unwrap().push(Seen::Join(self.match_number, player));
        let _ = self.notify.send(());
    }

    fn on_leave(&mut self, player: u32) {
        self.seen.lock().unwrap().push(Seen::Leave(self.match_number, player));
        let _ = self.notify.send(());
    }

    fn on_packet(&mut self, player: u32, _packet: Packet, _recv_at: i64) {
        self.seen.lock().unwrap().push(Seen::Packet(self.match_number, player));
        let _ = self.notify.send(());
    }
}

struct Fixture {
    matchmaker: Matchmaker,
    collector: Arc<Collector>,
    seen: Arc<Mutex<Vec<Seen>>>,
    events: mpsc::UnboundedReceiver<()>,
    created: Arc<AtomicUsize>,
}

impl Fixture {
    fn new(players_per_match: usize) -> Fixture {
        let seen = Arc::new(Mutex::new(Vec::new()));
        let created = Arc::new(AtomicUsize::new(0));
        let (notify, events) = mpsc::unbounded_channel();
        let factory: GameFactory = {
            let (seen, created) = (seen.clone(), created.clone());
            Box::new(move || {
                let match_number = created.fetch_add(1, Ordering::Relaxed) + 1;
                Box::new(RecordingGame { match_number, seen: seen.clone(), notify: notify.clone() })
            })
        };
        let collector = Arc::new(Collector::new("rust", "room"));
        let matchmaker = Matchmaker::new(factory, players_per_match, collector.clone());
        Fixture { matchmaker, collector, seen, events, created }
    }

    /// Waits until the match tasks handled `count` more events.
    async fn wait_for(&mut self, count: usize) {
        for _ in 0..count {
            self.events.recv().await.expect("event");
        }
    }
}

fn ping() -> Packet {
    Packet::new(MessageType::Ping, 1, Vec::new())
}

#[tokio::test]
async fn players_fill_the_open_match_in_order_then_a_new_match_opens() {
    let mut fixture = Fixture::new(PLAYERS_PER_MATCH);
    for player in 1..=4 {
        fixture.matchmaker.on_join(player);
    }
    fixture.wait_for(4).await;
    assert_eq!(fixture.created.load(Ordering::Relaxed), 2);
    let seen = fixture.seen.lock().unwrap();
    let first_match: Vec<&Seen> = seen.iter().filter(|event| matches!(event, Seen::Join(1, _))).collect();
    assert_eq!(first_match, vec![&Seen::Join(1, 1), &Seen::Join(1, 2), &Seen::Join(1, 3)]);
    assert!(seen.contains(&Seen::Join(2, 4)));
}

#[tokio::test]
async fn packets_go_to_the_match_of_the_player() {
    let mut fixture = Fixture::new(1);
    fixture.matchmaker.on_join(1);
    fixture.matchmaker.on_join(2);
    fixture.matchmaker.on_packet(2, ping(), 0);
    fixture.wait_for(3).await;
    assert!(fixture.seen.lock().unwrap().contains(&Seen::Packet(2, 2)));
}

#[tokio::test]
async fn packet_of_an_unknown_player_counts_an_error() {
    let fixture = Fixture::new(PLAYERS_PER_MATCH);
    fixture.matchmaker.on_packet(99, ping(), 0);
    assert_eq!(fixture.collector.flush().errors, 1);
}

#[tokio::test]
async fn a_full_inbox_counts_an_error() {
    let fixture = Fixture::new(PLAYERS_PER_MATCH);
    fixture.matchmaker.on_join(1);
    // The test runtime has one thread, so the match task cannot run between these calls.
    for _ in 0..crate::match_::INBOX_SIZE + 3 {
        fixture.matchmaker.on_packet(1, ping(), 0);
    }
    assert_eq!(fixture.collector.flush().errors, 3);
}

#[tokio::test]
async fn a_leaving_player_does_not_free_a_place() {
    let mut fixture = Fixture::new(2);
    fixture.matchmaker.on_join(1);
    fixture.matchmaker.on_join(2);
    fixture.matchmaker.on_leave(1);
    fixture.matchmaker.on_join(3);
    fixture.wait_for(4).await;
    assert_eq!(fixture.created.load(Ordering::Relaxed), 2);
    assert!(fixture.seen.lock().unwrap().contains(&Seen::Join(2, 3)));
}

#[tokio::test]
async fn an_empty_match_ends_and_the_next_player_opens_a_new_one() {
    let mut fixture = Fixture::new(2);
    fixture.matchmaker.on_join(1);
    fixture.matchmaker.on_leave(1);
    fixture.matchmaker.on_leave(404);
    fixture.matchmaker.on_join(2);
    fixture.wait_for(3).await;
    assert_eq!(fixture.created.load(Ordering::Relaxed), 2);
}
