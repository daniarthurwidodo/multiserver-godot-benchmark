package mpbench.app;

import java.io.IOException;
import mpbench.applog.Log;

/** Command line entry point of the Java benchmark server. */
public final class Main {
    private static final int EXIT_OK = 0;
    private static final int EXIT_FAILURE = 1;

    private Main() {
    }

    public static void main(String[] args) {
        Config config = readConfig(args);
        ServerApp app;
        try {
            app = ServerApp.start(config);
        } catch (IOException | RuntimeException error) {
            Log.error("server failed", "error", String.valueOf(error.getMessage()));
            System.exit(EXIT_FAILURE);
            return;
        }
        Runtime.getRuntime().addShutdownHook(new Thread(() -> stopAndExit(app), "shutdown"));
        try {
            app.awaitStop();
        } catch (InterruptedException error) {
            Thread.currentThread().interrupt();
        }
    }

    private static Config readConfig(String[] args) {
        try {
            Config config = CommandLine.parse(args);
            Log.configure(config.serviceName(), config.logLevel(), System.err);
            return config;
        } catch (IllegalArgumentException error) {
            Log.error("bad flag", "error", error.getMessage());
            System.exit(EXIT_FAILURE);
            throw error;
        }
    }

    /** The JVM exits with 143 after SIGTERM. A clean stop must exit with 0, so the hook halts the JVM itself. */
    private static void stopAndExit(ServerApp app) {
        app.close();
        Runtime.getRuntime().halt(EXIT_OK);
    }
}
