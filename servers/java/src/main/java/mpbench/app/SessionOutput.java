package mpbench.app;

import mpbench.match.PlayerOutput;
import mpbench.protocol.Packet;
import mpbench.session.Manager;

/** Lets the games answer players through the session manager. Only app may know both modules. */
final class SessionOutput implements PlayerOutput {
    private final Manager sessions;

    SessionOutput(Manager sessions) {
        this.sessions = sessions;
    }

    @Override
    public void send(long player, Packet packet, long recvAt) {
        sessions.send(player, packet, recvAt);
    }

    @Override
    public void reject(long player, String reason) {
        sessions.reject(player, reason);
    }
}
