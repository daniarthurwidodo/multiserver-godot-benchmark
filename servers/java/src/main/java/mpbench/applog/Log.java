package mpbench.applog;

import java.io.PrintStream;
import java.time.Instant;
import java.util.Locale;

/**
 * JSON log lines, one per call. The fields are {@code time}, {@code level}, {@code msg}, {@code service}
 * and then the key-value pairs of the call. The format is the format of the Go servers.
 */
public final class Log {
    public enum Level { DEBUG, INFO, WARN, ERROR }

    private static final Object LOCK = new Object();
    private static volatile Level threshold = Level.INFO;
    private static volatile String service = "java-server";
    private static volatile PrintStream out = System.err;

    private Log() {
    }

    /** Sets service, level and output. Throws IllegalArgumentException when the level is unknown. */
    public static void configure(String serviceName, String levelName, PrintStream output) {
        Level level;
        try {
            level = Level.valueOf(levelName.toUpperCase(Locale.ROOT));
        } catch (IllegalArgumentException error) {
            throw new IllegalArgumentException("log level \"" + levelName + "\" is not debug, info, warn or error");
        }
        synchronized (LOCK) {
            threshold = level;
            service = serviceName;
            out = output;
        }
    }

    public static void debug(String message, Object... fields) {
        write(Level.DEBUG, message, fields);
    }

    public static void info(String message, Object... fields) {
        write(Level.INFO, message, fields);
    }

    public static void warn(String message, Object... fields) {
        write(Level.WARN, message, fields);
    }

    public static void error(String message, Object... fields) {
        write(Level.ERROR, message, fields);
    }

    private static void write(Level level, String message, Object[] fields) {
        if (level.compareTo(threshold) < 0) {
            return;
        }
        JsonObject line = new JsonObject()
                .put("time", Instant.now().toString())
                .put("level", level.name())
                .put("msg", message)
                .put("service", service);
        for (int index = 0; index + 1 < fields.length; index += 2) {
            line.put(String.valueOf(fields[index]), fields[index + 1]);
        }
        out.println(line);
    }
}
