use std::sync::Arc;

use crate::match_::{Game, PlayerOutput};
use crate::protocol::{MessageType, Packet, ROOM_SENDER_BYTES};

const REASON_PAYLOAD_TOO_SHORT: &str = "room ping payload shorter than the sender session";

/// Sends every ping to every member of the room, including the sender, in the order of joining.
pub struct Room {
    output: Arc<dyn PlayerOutput>,
    members: Vec<u32>,
}

impl Room {
    pub fn new(output: Arc<dyn PlayerOutput>) -> Room {
        Room { output, members: Vec::new() }
    }
}

impl Game for Room {
    fn on_join(&mut self, player: u32) {
        self.members.push(player);
    }

    fn on_leave(&mut self, player: u32) {
        if let Some(index) = self.members.iter().position(|member| *member == player) {
            self.members.remove(index);
        }
    }

    fn on_packet(&mut self, player: u32, packet: Packet, recv_at: i64) {
        if packet.msg_type != MessageType::Ping {
            return;
        }
        if packet.payload.len() < ROOM_SENDER_BYTES {
            self.output.reject(player, REASON_PAYLOAD_TOO_SHORT);
            return;
        }
        let message = Packet::new(MessageType::Ping, packet.client_time, packet.payload);
        for member in &self.members {
            self.output.send(*member, &message, recv_at);
        }
    }
}

#[cfg(test)]
pub mod tests_support {
    use super::*;
    use std::sync::Mutex;

    /// Remembers what a game sends: (player, packet, recv_at) and (player, reason).
    #[derive(Default)]
    pub struct RecordingOutput {
        pub sent: Mutex<Vec<(u32, Packet, i64)>>,
        pub rejected: Mutex<Vec<(u32, &'static str)>>,
    }

    impl PlayerOutput for RecordingOutput {
        fn send(&self, player: u32, packet: &Packet, recv_at: i64) {
            self.sent.lock().unwrap().push((player, packet.clone(), recv_at));
        }

        fn reject(&self, player: u32, reason: &'static str) {
            self.rejected.lock().unwrap().push((player, reason));
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::games::room::tests_support::RecordingOutput;

    fn room_with_members(members: &[u32]) -> (Room, Arc<RecordingOutput>) {
        let output = Arc::new(RecordingOutput::default());
        let mut room = Room::new(output.clone());
        for member in members {
            room.on_join(*member);
        }
        (room, output)
    }

    fn room_ping(sender: u32, extra: &[u8]) -> Packet {
        let mut payload = sender.to_le_bytes().to_vec();
        payload.extend_from_slice(extra);
        Packet::new(MessageType::Ping, 55, payload)
    }

    #[test]
    fn a_ping_goes_to_every_member_in_join_order_including_the_sender() {
        let (mut room, output) = room_with_members(&[10, 11, 12]);
        let ping = room_ping(11, &[9, 9]);
        room.on_packet(11, ping.clone(), 777);
        let sent = output.sent.lock().unwrap();
        let receivers: Vec<u32> = sent.iter().map(|(player, _, _)| *player).collect();
        assert_eq!(receivers, vec![10, 11, 12]);
        for (_, packet, recv_at) in sent.iter() {
            assert_eq!((packet.client_time, &packet.payload, *recv_at), (55, &ping.payload, 777));
        }
    }

    #[test]
    fn a_payload_with_only_the_sender_session_is_delivered() {
        let (mut room, output) = room_with_members(&[1, 2]);
        room.on_packet(1, room_ping(1, &[]), 0);
        assert_eq!(output.sent.lock().unwrap().len(), 2);
        assert!(output.rejected.lock().unwrap().is_empty());
    }

    #[test]
    fn a_short_payload_is_rejected_and_not_sent() {
        let (mut room, output) = room_with_members(&[1, 2]);
        room.on_packet(1, Packet::new(MessageType::Ping, 1, vec![]), 0);
        room.on_packet(1, Packet::new(MessageType::Ping, 1, vec![1, 2, 3]), 0);
        assert!(output.sent.lock().unwrap().is_empty());
        assert_eq!(output.rejected.lock().unwrap().len(), 2);
    }

    #[test]
    fn a_member_that_left_gets_nothing_and_the_others_keep_their_order() {
        let (mut room, output) = room_with_members(&[1, 2, 3]);
        room.on_leave(2);
        room.on_leave(404);
        room.on_packet(1, room_ping(1, &[]), 0);
        let receivers: Vec<u32> = output.sent.lock().unwrap().iter().map(|(player, _, _)| *player).collect();
        assert_eq!(receivers, vec![1, 3]);
    }

    #[test]
    fn other_message_types_are_ignored() {
        let (mut room, output) = room_with_members(&[1]);
        room.on_packet(1, Packet::new(MessageType::Input, 1, vec![]), 0);
        assert!(output.sent.lock().unwrap().is_empty());
        assert!(output.rejected.lock().unwrap().is_empty());
    }
}
