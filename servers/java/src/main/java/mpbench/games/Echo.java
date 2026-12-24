package mpbench.games;

import mpbench.match.Game;
import mpbench.match.PlayerOutput;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;

/** Sends every ping back unchanged. */
public final class Echo implements Game {
    private final PlayerOutput output;

    public Echo(PlayerOutput output) {
        this.output = output;
    }

    @Override
    public void onJoin(long player) {
        // Echo keeps no state for a player.
    }

    @Override
    public void onLeave(long player) {
        // Echo keeps no state for a player.
    }

    @Override
    public void onPacket(long player, Packet packet, long recvAt) {
        if (packet.type() != MessageType.PING) {
            return;
        }
        output.send(player, Packet.of(MessageType.PING, packet.clientTime(), packet.payload()), recvAt);
    }
}
