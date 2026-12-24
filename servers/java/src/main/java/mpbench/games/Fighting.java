package mpbench.games;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Map;
import java.util.function.Consumer;
import mpbench.match.Game;
import mpbench.match.PlayerOutput;
import mpbench.protocol.EventKind;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import mpbench.protocol.Protocol;

/** Relays inputs between two players and compares their checksums and results. It does not simulate the game. */
public final class Fighting implements Game {
    static final int MAX_WAITING_FRAMES = 8;
    static final String REASON_INVALID_INPUT = "fighting input payload is not valid";
    static final String REASON_INVALID_CHECKSUM = "fighting checksum payload is not valid";
    static final String REASON_INVALID_RESULT = "fighting result payload is not valid";
    static final String REASON_EMPTY_EVENT = "fighting event has no kind byte";
    static final String REASON_UNKNOWN_EVENT = "fighting event kind is not accepted from a client";

    private static final class Player {
        private final long id;
        private boolean isPresent = true;

        Player(long id) {
            this.id = id;
        }
    }

    private record ChecksumEntry(long frame, long hash, int slot) {
    }

    /** One packet with the slot of its sender. */
    private record Message(int slot, long player, Packet packet, long recvAt) {
    }

    private final PlayerOutput output;
    private final DesyncCounter desyncs;
    private final long seed;
    private final List<Player> players = new ArrayList<>();
    private final List<ChecksumEntry> waiting = new ArrayList<>();
    private final byte[][] results = new byte[Protocol.FIGHTING_PLAYERS][];
    private final Map<MessageType, Consumer<Message>> typeHandlers = Map.of(
            MessageType.INPUT, this::onInput,
            MessageType.EVENT, this::onEvent,
            MessageType.RESULT, this::onResult);
    private final Map<EventKind, Consumer<Message>> eventHandlers = Map.of(
            EventKind.CHECKSUM, this::onChecksum,
            EventKind.ACK, message -> { });
    private boolean isResultSent;

    /** The seed is the match ID XOR the xorshift32 seed. */
    public Fighting(PlayerOutput output, DesyncCounter desyncs, long matchId) {
        this.output = output;
        this.desyncs = desyncs;
        this.seed = (matchId ^ Protocol.XORSHIFT32_SEED) & Protocol.MAX_U32;
    }

    @Override
    public void onJoin(long player) {
        if (players.size() >= Protocol.FIGHTING_PLAYERS) {
            return;
        }
        players.add(new Player(player));
        if (players.size() == Protocol.FIGHTING_PLAYERS) {
            startMatch();
        }
    }

    private void startMatch() {
        for (int slot = 0; slot < players.size(); slot++) {
            sendToSlot(slot, FightingWire.reliableEvent(FightingWire.matchStartPayload(slot, seed)), 0);
        }
    }

    @Override
    public void onLeave(long player) {
        int slot = slotOf(player);
        if (slot >= 0) {
            players.get(slot).isPresent = false;
        }
    }

    @Override
    public void onPacket(long player, Packet packet, long recvAt) {
        int slot = slotOf(player);
        Consumer<Message> handler = typeHandlers.get(packet.type());
        if (slot < 0 || handler == null) {
            return;
        }
        handler.accept(new Message(slot, player, packet, recvAt));
    }

    private int slotOf(long player) {
        for (int slot = 0; slot < players.size(); slot++) {
            if (players.get(slot).id == player) {
                return slot;
            }
        }
        return -1;
    }

    private void sendToSlot(int slot, Packet packet, long recvAt) {
        if (slot < 0 || slot >= players.size() || !players.get(slot).isPresent) {
            return;
        }
        output.send(players.get(slot).id, packet, recvAt);
    }

    private void broadcast(Packet packet, Message trigger) {
        Packet stamped = packet.withClientTime(trigger.packet.clientTime());
        for (int slot = 0; slot < players.size(); slot++) {
            sendToSlot(slot, stamped, trigger.recvAt);
        }
    }

    private void onInput(Message input) {
        byte[] payload = input.packet.payload();
        if (!FightingWire.isValidInput(payload)) {
            output.reject(input.player, REASON_INVALID_INPUT);
            return;
        }
        Packet relayed = Packet.of(MessageType.INPUT, input.packet.clientTime(), payload);
        sendToSlot(Protocol.FIGHTING_PLAYERS - 1 - input.slot, relayed, input.recvAt);
    }

    private void onEvent(Message event) {
        byte[] payload = event.packet.payload();
        if (payload.length == 0) {
            output.reject(event.player, REASON_EMPTY_EVENT);
            return;
        }
        EventKind kind = EventKind.fromValue(payload[0] & Protocol.MAX_U8);
        Consumer<Message> handler = kind == null ? null : eventHandlers.get(kind);
        if (handler == null) {
            output.reject(event.player, REASON_UNKNOWN_EVENT);
            return;
        }
        handler.accept(event);
    }

    private void onChecksum(Message event) {
        byte[] payload = event.packet.payload();
        if (payload.length != FightingWire.CHECKSUM_BYTES) {
            output.reject(event.player, REASON_INVALID_CHECKSUM);
            return;
        }
        long frame = FightingWire.checksumFrame(payload);
        long hash = FightingWire.checksumHash(payload);
        int index = indexOfWaitingFrame(frame);
        if (index < 0) {
            holdChecksum(new ChecksumEntry(frame, hash, event.slot));
            return;
        }
        ChecksumEntry first = waiting.get(index);
        if (first.slot == event.slot) {
            return;
        }
        waiting.remove(index);
        if (first.hash != hash) {
            desyncs.addDesync();
            broadcast(FightingWire.reliableEvent(FightingWire.desyncPayload(frame)), event);
        }
    }

    private int indexOfWaitingFrame(long frame) {
        for (int index = 0; index < waiting.size(); index++) {
            if (waiting.get(index).frame == frame) {
                return index;
            }
        }
        return -1;
    }

    private void holdChecksum(ChecksumEntry entry) {
        waiting.add(entry);
        if (waiting.size() > MAX_WAITING_FRAMES) {
            waiting.remove(0);
        }
    }

    private void onResult(Message report) {
        byte[] payload = report.packet.payload();
        if (payload.length != FightingWire.RESULT_BYTES) {
            output.reject(report.player, REASON_INVALID_RESULT);
            return;
        }
        if (results[report.slot] == null) {
            results[report.slot] = payload;
        }
        finishIfComplete(report);
    }

    private void finishIfComplete(Message trigger) {
        byte[] first = results[0];
        byte[] second = results[1];
        if (first == null || second == null || isResultSent) {
            return;
        }
        isResultSent = true;
        int status = FightingWire.RESULT_SAME;
        if (!Arrays.equals(first, second)) {
            status = FightingWire.RESULT_DIFFERENT;
            desyncs.addDesync();
        }
        broadcast(FightingWire.resultReply(status, first), trigger);
    }
}
