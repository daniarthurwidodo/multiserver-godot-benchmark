package mpbench.app;

import io.netty.channel.DefaultEventLoopGroup;
import io.netty.channel.EventLoopGroup;
import io.netty.util.concurrent.DefaultThreadFactory;
import java.io.IOException;
import java.nio.file.Path;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.atomic.AtomicLong;
import java.util.concurrent.Executors;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.TimeUnit;
import mpbench.applog.Log;
import mpbench.match.Match;
import mpbench.matchmaking.Matchmaker;
import mpbench.metrics.Collector;
import mpbench.metrics.LineWriter;
import mpbench.protocol.Protocol;
import mpbench.protocol.Scenario;
import mpbench.session.Manager;
import mpbench.transport.EventLoops;
import mpbench.transport.UdpServer;
import mpbench.transport.WsServer;

/**
 * Reads the configuration and connects all modules. Only this module knows all the others.
 *
 * <p>Threads: one UDP event loop, one accept loop, and for WebSocket and for the matches one event loop
 * for each CPU that the container gives (availableProcessors).
 */
public final class ServerApp {
    private static final int UDP_THREADS = 1;
    private static final int ACCEPT_THREADS = 1;
    private static final long TICK_SECONDS = 1;
    /** Half of the ack delay of the protocol: an ack event is never more than this late. */
    private static final long RELIABILITY_TICK_MILLIS = Protocol.ACK_DELAY_MS / 2;
    private static final long SHUTDOWN_QUIET_MILLIS = 0;
    private static final long SHUTDOWN_TIMEOUT_MILLIS = 2000;

    private final EventLoopGroup udpGroup;
    private final EventLoopGroup acceptGroup;
    private final EventLoopGroup wsGroup;
    private final EventLoopGroup gameGroup;
    private final ScheduledExecutorService scheduler;
    private final Collector collector;
    private final Manager sessions;
    private final CountDownLatch stopped = new CountDownLatch(1);
    private UdpServer udpServer;
    private WsServer wsServer;
    private LineWriter metricsWriter;
    private boolean isClosed;

    /** Starts the server. Throws IllegalArgumentException for a bad setting and IOException for a socket or file error. */
    public static ServerApp start(Config config) throws IOException {
        Scenario scenario = Scenario.fromName(config.scenario());
        ScenarioSetup setup = scenario == null ? null : ScenarioSetup.of(scenario);
        if (setup == null) {
            throw new IllegalArgumentException(
                    "unknown scenario \"" + config.scenario() + "\": use echo, room or fighting");
        }
        Log.info("server starting", "lang", config.lang(), "scenario", config.scenario(), "udp", config.udp(),
                "ws", config.ws(), "metrics", config.metrics(), "transport", EventLoops.name());
        ServerApp app = new ServerApp(config, scenario, setup);
        Log.info("server ready", "scenario", config.scenario(),
                "udp", app.udpServer.localAddress().toString(), "ws", app.wsServer.localAddress().toString());
        return app;
    }

    private ServerApp(Config config, Scenario scenario, ScenarioSetup setup) throws IOException {
        int cpus = Runtime.getRuntime().availableProcessors();
        udpGroup = EventLoops.newGroup(UDP_THREADS, "udp");
        acceptGroup = EventLoops.newGroup(ACCEPT_THREADS, "ws-accept");
        wsGroup = EventLoops.newGroup(cpus, "ws-io");
        gameGroup = new DefaultEventLoopGroup(cpus, new DefaultThreadFactory("game"));
        scheduler = Executors.newSingleThreadScheduledExecutor(new DefaultThreadFactory("scheduler", true));
        collector = new Collector(new Collector.Labels(config.lang(), config.scenario()));
        sessions = new Manager(scenario, collector);
        SessionOutput output = new SessionOutput(sessions);
        AtomicLong matchCount = new AtomicLong();
        sessions.setListener(new Matchmaker(
                () -> Match.start(setup.build().apply(new ScenarioSetup.GameParts(
                        output, collector::addDesync, matchCount.incrementAndGet())), gameGroup.next()),
                setup.playersPerMatch(), collector));
        try {
            udpServer = UdpServer.listen(Addresses.parse(config.udp()), sessions, udpGroup);
            wsServer = WsServer.listen(Addresses.parse(config.ws()), sessions, new WsServer.Groups(acceptGroup, wsGroup));
            metricsWriter = new LineWriter(Path.of(config.metrics()));
        } catch (IOException | RuntimeException error) {
            releaseResources();
            throw error;
        }
        scheduler.scheduleAtFixedRate(this::sweepIdleSessions, TICK_SECONDS, TICK_SECONDS, TimeUnit.SECONDS);
        scheduler.scheduleAtFixedRate(this::writeMetricsLine, TICK_SECONDS, TICK_SECONDS, TimeUnit.SECONDS);
        scheduler.scheduleWithFixedDelay(this::pollReliableSessions, RELIABILITY_TICK_MILLIS, RELIABILITY_TICK_MILLIS,
                TimeUnit.MILLISECONDS);
    }

    private void pollReliableSessions() {
        try {
            sessions.pollReliable();
        } catch (RuntimeException error) {
            Log.error("reliability poll failed", "error", error.toString());
        }
    }

    private void sweepIdleSessions() {
        try {
            sessions.removeIdle();
        } catch (RuntimeException error) {
            Log.error("idle sweep failed", "error", error.toString());
        }
    }

    private void writeMetricsLine() {
        try {
            metricsWriter.write(collector.flush());
        } catch (IOException | RuntimeException error) {
            Log.error("write metrics line failed", "error", error.toString());
        }
    }

    /** Blocks until {@link #close()} has run. */
    public void awaitStop() throws InterruptedException {
        stopped.await();
    }

    /** Stops the server: closes the sockets, writes the last metrics line and closes the metrics file. */
    public synchronized void close() {
        if (isClosed) {
            return;
        }
        isClosed = true;
        scheduler.shutdown();
        udpServer.close();
        wsServer.close();
        sessions.removeAll();
        writeMetricsLine();
        releaseResources();
        try {
            metricsWriter.close();
        } catch (IOException error) {
            Log.error("close metrics file failed", "error", error.toString());
        }
        Log.info("server stopped");
        stopped.countDown();
    }

    private void releaseResources() {
        if (udpServer != null) {
            udpServer.close();
        }
        if (wsServer != null) {
            wsServer.close();
        }
        scheduler.shutdownNow();
        for (EventLoopGroup group : new EventLoopGroup[] {udpGroup, acceptGroup, wsGroup, gameGroup}) {
            group.shutdownGracefully(SHUTDOWN_QUIET_MILLIS, SHUTDOWN_TIMEOUT_MILLIS, TimeUnit.MILLISECONDS);
        }
    }
}
