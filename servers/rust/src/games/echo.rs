use crate::match_::{Game, PlayerOutput};
use crate::protocol::{MessageType, Packet};
use std::sync::Arc;

/// Sends every ping back unchanged.
pub struct Echo {
    output: Arc<dyn PlayerOutput>,
}

impl Echo {
    pub fn new(output: Arc<dyn PlayerOutput>) -> Echo {
        Echo { output }
    }
}

impl Game for Echo {
    fn on_join(&mut self, _player: u32) {}

    fn on_leave(&mut self, _player: u32) {}

    fn on_packet(&mut self, player: u32, packet: Packet, recv_at: i64) {
        if packet.msg_type != MessageType::Ping {
            return;
        }
        let reply = Packet::new(MessageType::Ping, packet.client_time, packet.payload);
        self.output.send(player, &reply, recv_at);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::games::room::tests_support::RecordingOutput;

    #[test]
    fn a_ping_comes_back_with_the_same_client_time_and_payload() {
        let output = Arc::new(RecordingOutput::default());
        let mut echo = Echo::new(output.clone());
        echo.on_packet(7, Packet::new(MessageType::Ping, 99, vec![1, 2, 3]), 123);
        let sent = output.sent.lock().unwrap();
        assert_eq!(sent.len(), 1);
        let (player, packet, recv_at) = &sent[0];
        assert_eq!((*player, packet.client_time, packet.payload.clone(), *recv_at), (7, 99, vec![1, 2, 3], 123));
        assert_eq!(packet.msg_type, MessageType::Ping);
    }

    #[test]
    fn other_message_types_get_no_reply() {
        let output = Arc::new(RecordingOutput::default());
        let mut echo = Echo::new(output.clone());
        echo.on_packet(7, Packet::new(MessageType::Input, 1, vec![]), 0);
        assert!(output.sent.lock().unwrap().is_empty());
    }
}
