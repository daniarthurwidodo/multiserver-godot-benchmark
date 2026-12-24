package mpbench.session;

import mpbench.protocol.Packet;

/** Receives the events of valid sessions. Matchmaking implements it. */
public interface Listener {
    void onJoin(long player);

    void onPacket(long player, Packet packet, long recvAt);

    void onLeave(long player);
}
