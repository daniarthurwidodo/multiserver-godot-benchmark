package mpbench.match;

import java.util.concurrent.Executor;
import java.util.concurrent.atomic.AtomicInteger;
import mpbench.applog.Log;
import mpbench.protocol.Packet;

/**
 * Runs the game of one match on one executor. The executor must run its tasks one at a time and in order.
 * An event loop does this. The events of one match never run at the same time.
 */
public final class Match {
    public static final int INBOX_SIZE = 256;

    private final Game game;
    private final Executor executor;
    private final AtomicInteger waitingPackets = new AtomicInteger();
    private volatile boolean isStopped;

    private Match(Game game, Executor executor) {
        this.game = game;
        this.executor = executor;
    }

    public static Match start(Game game, Executor executor) {
        return new Match(game, executor);
    }

    /** Queues a packet without waiting. It returns false when {@link #INBOX_SIZE} packets already wait. */
    public boolean deliver(long player, Packet packet, long recvAt) {
        if (waitingPackets.incrementAndGet() > INBOX_SIZE) {
            waitingPackets.decrementAndGet();
            return false;
        }
        run(() -> {
            waitingPackets.decrementAndGet();
            game.onPacket(player, packet, recvAt);
        });
        return true;
    }

    /** Queues a join event. A join is never dropped. */
    public void join(long player) {
        run(() -> game.onJoin(player));
    }

    /** Queues a leave event. */
    public void leave(long player) {
        run(() -> game.onLeave(player));
    }

    public boolean isStopped() {
        return isStopped;
    }

    /** Stops the match. Events that wait in the queue do not run. */
    public void stop() {
        isStopped = true;
    }

    private void run(Runnable event) {
        executor.execute(() -> {
            if (isStopped) {
                return;
            }
            try {
                event.run();
            } catch (RuntimeException error) {
                Log.error("match event failed", "error", error.toString());
            }
        });
    }
}
