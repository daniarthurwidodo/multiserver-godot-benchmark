package mpbench.games;

import java.util.ArrayList;
import java.util.List;
import mpbench.match.Game;
import mpbench.match.PlayerOutput;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import mpbench.protocol.Protocol;

/** Sends every ping to every member of the room, including the sender, in the order of joining. */
public final class Room implements Game {
    static final String REASON_PAYLOAD_TOO_SHORT = "room ping payload shorter than the sender session";

    private final PlayerOutput output;
    private final List<Long> members = new ArrayList<>();

    public Room(PlayerOutput output) {
        this.output = output;
    }

    @Override
    public void onJoin(long player) {
        members.add(player);
    }

    @Override
    public void onLeave(long player) {
        members.remove(Long.valueOf(player));
    }

    @Override
    public void onPacket(long player, Packet packet, long recvAt) {
        if (packet.type() != MessageType.PING) {
            return;
        }
        if (packet.payload().length < Protocol.ROOM_SENDER_BYTES) {
            output.reject(player, REASON_PAYLOAD_TOO_SHORT);
            return;
        }
        Packet message = Packet.of(MessageType.PING, packet.clientTime(), packet.payload());
        for (long member : members) {
            output.send(member, message, recvAt);
        }
    }
}
