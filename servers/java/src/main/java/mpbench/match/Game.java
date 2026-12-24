package mpbench.match;

import mpbench.protocol.Packet;

/** The rule set of one match. Only the executor of the match calls it, one call at a time. */
public interface Game {
    void onJoin(long player);

    void onLeave(long player);

    void onPacket(long player, Packet packet, long recvAt);
}
