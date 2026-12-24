package mpbench.match;

import mpbench.protocol.Packet;

/** What a game uses to answer a player. */
public interface PlayerOutput {
    /** Sends a packet to one player. recvAt is the arrival time of the packet that caused the reply, or 0. */
    void send(long player, Packet packet, long recvAt);

    /** Drops a packet of the player for the reason and counts one error. */
    void reject(long player, String reason);
}
