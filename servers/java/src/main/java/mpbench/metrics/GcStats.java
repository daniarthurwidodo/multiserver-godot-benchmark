package mpbench.metrics;

import com.sun.management.GarbageCollectionNotificationInfo;
import java.lang.management.GarbageCollectorMXBean;
import java.lang.management.ManagementFactory;
import java.util.concurrent.atomic.LongAccumulator;
import java.util.concurrent.atomic.LongAdder;
import javax.management.Notification;
import javax.management.NotificationEmitter;
import javax.management.openmbean.CompositeData;

/** Counts the stop-the-world garbage collection pauses since the previous {@link #drain()}. */
final class GcStats {
    /** The pauses of one interval. The JVM reports a pause in whole milliseconds. */
    record Pauses(long count, long maxUs, long totalUs) {
    }

    private static final long MICROS_PER_MILLI = 1000;
    private static final String CONCURRENT_COLLECTOR_MARK = "Concurrent";

    private final LongAdder count = new LongAdder();
    private final LongAdder totalUs = new LongAdder();
    private final LongAccumulator maxUs = new LongAccumulator(Math::max, 0);

    GcStats() {
        for (GarbageCollectorMXBean collector : ManagementFactory.getGarbageCollectorMXBeans()) {
            // The concurrent bean (G1 Concurrent GC) reports the whole cycle, not a pause. Skip it.
            if (collector instanceof NotificationEmitter emitter
                    && !collector.getName().contains(CONCURRENT_COLLECTOR_MARK)) {
                emitter.addNotificationListener(this::onNotification, null, null);
            }
        }
    }

    private void onNotification(Notification notification, Object handback) {
        if (!GarbageCollectionNotificationInfo.GARBAGE_COLLECTION_NOTIFICATION.equals(notification.getType())) {
            return;
        }
        GarbageCollectionNotificationInfo info =
                GarbageCollectionNotificationInfo.from((CompositeData) notification.getUserData());
        long pauseUs = info.getGcInfo().getDuration() * MICROS_PER_MILLI;
        count.increment();
        totalUs.add(pauseUs);
        maxUs.accumulate(pauseUs);
    }

    Pauses drain() {
        return new Pauses(count.sumThenReset(), maxUs.getThenReset(), totalUs.sumThenReset());
    }
}
