package mpbench.matchmaking;

import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import mpbench.applog.Limiter;
import mpbench.match.Match;
import mpbench.metrics.Collector;
import mpbench.protocol.Packet;
import mpbench.session.Listener;

/**
 * Puts players in the open match in order of arrival. The open match closes when it holds
 * playersPerMatch players. The next player opens a new match. A leaving player does not free a place.
 */
public final class Matchmaker implements Listener {
    private static final String REASON_NO_MATCH = "player has no match";
    private static final String REASON_INBOX_FULL = "match inbox full";

    /** A match and the count of its players. */
    private static final class Room {
        private final Match match;
        private int joined;
        private int present;

        Room(Match match) {
            this.match = match;
        }
    }

    private final MatchStarter starter;
    private final int playersPerMatch;
    private final Collector collector;
    private final Limiter dropped = new Limiter();
    private final Object lock = new Object();
    private final Map<Long, Room> rooms = new ConcurrentHashMap<>();
    private Room open;

    public Matchmaker(MatchStarter starter, int playersPerMatch, Collector collector) {
        this.starter = starter;
        this.playersPerMatch = playersPerMatch;
        this.collector = collector;
    }

    /** Queues the join event while it holds the lock. This keeps the join order of a match equal to the order of the places. */
    @Override
    public void onJoin(long player) {
        synchronized (lock) {
            if (open == null) {
                open = new Room(starter.start());
            }
            Room target = open;
            target.joined++;
            target.present++;
            rooms.put(player, target);
            if (target.joined >= playersPerMatch) {
                open = null;
            }
            target.match.join(player);
        }
    }

    @Override
    public void onPacket(long player, Packet packet, long recvAt) {
        Room found = rooms.get(player);
        if (found == null) {
            drop(REASON_NO_MATCH, player);
            return;
        }
        if (!found.match.deliver(player, packet, recvAt)) {
            drop(REASON_INBOX_FULL, player);
        }
    }

    private void drop(String reason, long player) {
        collector.addError();
        dropped.warn("packet dropped", "reason", reason, "session", player);
    }

    @Override
    public void onLeave(long player) {
        Room found;
        boolean isEmpty;
        synchronized (lock) {
            found = rooms.remove(player);
            if (found == null) {
                return;
            }
            found.present--;
            isEmpty = found.present == 0;
            if (isEmpty && open == found) {
                open = null;
            }
        }
        found.match.leave(player);
        if (isEmpty) {
            found.match.stop();
        }
    }

    /** The number of players that a match tracks. Tests use it. */
    int trackedPlayers() {
        return rooms.size();
    }

    /** The match of a player, or null. Tests use it. */
    Match matchOf(long player) {
        Room found = rooms.get(player);
        return found == null ? null : found.match;
    }
}
