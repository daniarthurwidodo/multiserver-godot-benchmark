package mpbench.matchmaking;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.concurrent.Executor;
import mpbench.match.Game;
import mpbench.match.Match;
import mpbench.metrics.Collector;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import org.junit.jupiter.api.Test;

class MatchmakerTest {
    private static final int ROOM_SIZE = 50;
    private static final long FIRST = 1;
    private static final long SECOND = 2;
    private static final long UNKNOWN = 999;

    private static final class RecordingGame implements Game {
        final List<Long> joined = Collections.synchronizedList(new ArrayList<>());
        final List<Long> left = Collections.synchronizedList(new ArrayList<>());

        @Override
        public void onJoin(long player) {
            joined.add(player);
        }

        @Override
        public void onLeave(long player) {
            left.add(player);
        }

        @Override
        public void onPacket(long player, Packet packet, long recvAt) {
        }
    }

    private final List<RecordingGame> games = new ArrayList<>();
    private final Collector collector = new Collector(new Collector.Labels("java", "room"));

    private Matchmaker newMatchmaker(int playersPerMatch) {
        Executor sameThread = Runnable::run;
        return new Matchmaker(() -> {
            RecordingGame game = new RecordingGame();
            games.add(game);
            return Match.start(game, sameThread);
        }, playersPerMatch, collector);
    }

    private static void joinPlayers(Matchmaker matchmaker, int count) {
        for (long player = 1; player <= count; player++) {
            matchmaker.onJoin(player);
        }
    }

    @Test
    void roomClosesAtRoomSizeAndNextPlayerOpensANewRoom() {
        Matchmaker matchmaker = newMatchmaker(ROOM_SIZE);
        joinPlayers(matchmaker, ROOM_SIZE + 1);

        assertEquals(2, games.size());
        assertEquals(ROOM_SIZE, games.get(0).joined.size());
        assertEquals(1, games.get(1).joined.size());
    }

    @Test
    void playersJoinTheirRoomInOrderOfArrival() {
        Matchmaker matchmaker = newMatchmaker(ROOM_SIZE);
        joinPlayers(matchmaker, ROOM_SIZE);

        for (int index = 0; index < ROOM_SIZE; index++) {
            assertEquals((long) (index + 1), games.get(0).joined.get(index));
        }
    }

    @Test
    void leavingPlayerDoesNotFreeItsPlace() {
        Matchmaker matchmaker = newMatchmaker(ROOM_SIZE);
        joinPlayers(matchmaker, ROOM_SIZE);
        matchmaker.onLeave(FIRST);
        matchmaker.onJoin(ROOM_SIZE + 1);

        assertEquals(2, games.size());
        assertEquals(List.of(FIRST), games.get(0).left);
    }

    @Test
    void emptyRoomIsRemovedAndItsMatchStops() {
        Matchmaker matchmaker = newMatchmaker(ROOM_SIZE);
        joinPlayers(matchmaker, 2);
        Match first = matchmaker.matchOf(FIRST);
        matchmaker.onLeave(FIRST);
        matchmaker.onLeave(SECOND);

        assertEquals(0, matchmaker.trackedPlayers());
        assertTrue(first.isStopped());
    }

    @Test
    void emptyOpenRoomIsNotReused() {
        Matchmaker matchmaker = newMatchmaker(ROOM_SIZE);
        matchmaker.onJoin(FIRST);
        matchmaker.onLeave(FIRST);
        matchmaker.onJoin(SECOND);

        assertEquals(2, games.size());
    }

    @Test
    void echoGroupingGivesEachPlayerItsOwnMatch() {
        Matchmaker matchmaker = newMatchmaker(1);
        joinPlayers(matchmaker, 3);

        assertEquals(3, games.size());
    }

    @Test
    void leaveOfAnUnknownPlayerIsIgnored() {
        newMatchmaker(ROOM_SIZE).onLeave(UNKNOWN);
    }

    @Test
    void packetOfAnUnknownPlayerIsDroppedAndCountedAsOneError() {
        Matchmaker matchmaker = newMatchmaker(ROOM_SIZE);
        matchmaker.onPacket(UNKNOWN, Packet.of(MessageType.PING, 0, new byte[0]), 0);

        assertTrue(collector.flush().contains("\"errors\":1"));
    }
}
