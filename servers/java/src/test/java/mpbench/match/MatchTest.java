package mpbench.match;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.List;
import java.util.Queue;
import java.util.concurrent.Executor;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import org.junit.jupiter.api.Test;

class MatchTest {
    private static final long PLAYER = 1;

    /** An executor that keeps tasks until the test runs them. */
    private static final class ManualExecutor implements Executor {
        final Queue<Runnable> tasks = new ArrayDeque<>();

        @Override
        public void execute(Runnable task) {
            tasks.add(task);
        }

        void runAll() {
            while (!tasks.isEmpty()) {
                tasks.remove().run();
            }
        }
    }

    private static class RecordingGame implements Game {
        final List<String> events = new ArrayList<>();

        @Override
        public void onJoin(long player) {
            events.add("join");
        }

        @Override
        public void onLeave(long player) {
            events.add("leave");
        }

        @Override
        public void onPacket(long player, Packet packet, long recvAt) {
            events.add("packet");
        }
    }

    private static Packet ping() {
        return Packet.of(MessageType.PING, 0, new byte[0]);
    }

    @Test
    void eventsRunInTheOrderTheyWereQueued() {
        ManualExecutor executor = new ManualExecutor();
        RecordingGame game = new RecordingGame();
        Match match = Match.start(game, executor);
        match.join(PLAYER);
        match.deliver(PLAYER, ping(), 1);
        match.leave(PLAYER);
        executor.runAll();

        assertEquals(List.of("join", "packet", "leave"), game.events);
    }

    @Test
    void deliverRefusesPacketsWhenTheInboxIsFull() {
        ManualExecutor executor = new ManualExecutor();
        Match match = Match.start(new RecordingGame(), executor);
        for (int index = 0; index < Match.INBOX_SIZE; index++) {
            assertTrue(match.deliver(PLAYER, ping(), 1));
        }
        assertFalse(match.deliver(PLAYER, ping(), 1));
        executor.runAll();
        assertTrue(match.deliver(PLAYER, ping(), 1));
    }

    @Test
    void stoppedMatchDropsQueuedEvents() {
        ManualExecutor executor = new ManualExecutor();
        RecordingGame game = new RecordingGame();
        Match match = Match.start(game, executor);
        match.join(PLAYER);
        match.stop();
        executor.runAll();

        assertTrue(match.isStopped());
        assertEquals(List.of(), game.events);
    }

    @Test
    void failingGameDoesNotStopTheMatch() {
        ManualExecutor executor = new ManualExecutor();
        Game failing = new RecordingGame() {
            @Override
            public void onJoin(long player) {
                throw new IllegalStateException("test failure");
            }
        };
        Match match = Match.start(failing, executor);
        match.join(PLAYER);
        match.deliver(PLAYER, ping(), 1);
        executor.runAll();

        assertFalse(match.isStopped());
    }
}
