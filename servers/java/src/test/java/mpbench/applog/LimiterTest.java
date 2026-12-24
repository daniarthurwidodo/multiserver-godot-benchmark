package mpbench.applog;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.atomic.AtomicLong;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

class LimiterTest {
    private static final long ONE_SECOND_NANOS = 1_000_000_000L;
    private static final int ATTEMPTS = 12;

    private final ByteArrayOutputStream captured = new ByteArrayOutputStream();

    @BeforeEach
    void captureLog() {
        Log.configure("java-server", "debug", new PrintStream(captured, true, StandardCharsets.UTF_8));
    }

    @AfterEach
    void restoreLog() {
        Log.configure("java-server", "info", System.err);
    }

    private String[] lines() {
        String text = captured.toString(StandardCharsets.UTF_8).trim();
        return text.isEmpty() ? new String[0] : text.split("\n");
    }

    @Test
    void passesFiveLinesEachSecondThenReportsTheDroppedCount() {
        AtomicLong clock = new AtomicLong();
        Limiter limiter = new Limiter(clock::get);
        for (int attempt = 0; attempt < ATTEMPTS; attempt++) {
            limiter.warn("packet rejected", "reason", "test");
        }
        assertEquals(Limiter.MAX_LINES_PER_WINDOW, lines().length);

        clock.addAndGet(ONE_SECOND_NANOS);
        limiter.warn("packet rejected", "reason", "test");
        String[] all = lines();
        assertEquals(Limiter.MAX_LINES_PER_WINDOW + 1, all.length);
        assertTrue(all[all.length - 1].contains("\"suppressed_since_last_log\":" + (ATTEMPTS - Limiter.MAX_LINES_PER_WINDOW)),
                all[all.length - 1]);
    }

    @Test
    void logLineHasTheFieldsOfTheSpec() {
        Log.warn("packet rejected", "reason", "bad \"quote\"", "bytes", 3);
        String line = lines()[0];
        assertTrue(line.matches("\\{\"time\":\"[^\"]+\",\"level\":\"WARN\",\"msg\":\"packet rejected\","
                + "\"service\":\"java-server\",\"reason\":\"bad \\\\\"quote\\\\\"\",\"bytes\":3\\}"), line);
    }

    @Test
    void levelFiltersLowerLines() {
        Log.configure("java-server", "warn", new PrintStream(captured, true, StandardCharsets.UTF_8));
        Log.info("hidden");
        Log.debug("hidden");
        Log.error("shown");
        assertEquals(1, lines().length);
    }
}
