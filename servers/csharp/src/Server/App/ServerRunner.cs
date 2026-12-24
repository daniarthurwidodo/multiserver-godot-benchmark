using System.Runtime;
using System.Runtime.InteropServices;
using MpBench.Logging;
using MpBench.Match;
using MpBench.Matchmaking;
using MpBench.Metrics;
using MpBench.Session;
using MpBench.Transport;

namespace MpBench.App;

public static class ServerRunner
{
    public static async Task RunAsync(Config config, CancellationToken stop)
    {
        if (!ScenarioSetups.TryGet(config.Scenario, out var scenario, out var setup))
        {
            throw new ArgumentException($"unknown scenario \"{config.Scenario}\": use echo, room or fighting");
        }
        LogStart(config);
        var collector = new Collector(new CollectorLabels(Collector.SourceServer, config.Lang, config.Scenario), new ProcessSampler());
        var sessions = new SessionManager(scenario, collector);
        var output = new SessionOutput(sessions);
        int matchCount = 0;
        IGame NewGame() => setup.BuildGame(new GameParts(output, collector.AddDesync, (uint)Interlocked.Increment(ref matchCount)));
        sessions.SetListener(new Matchmaker(NewGame, setup.PlayersPerMatch, collector));

        using var udp = UdpServer.Listen(ListenAddress.Parse(config.UdpAddress), sessions);
        await using var webSocket = WebSocketServer.Create(ListenAddress.Parse(config.WsAddress), sessions);
        await webSocket.StartAsync();
        using var writer = new MetricsLineWriter(config.MetricsPath);
        Log.Info("server ready", "scenario", config.Scenario, "udp", udp.LocalEndPoint?.ToString(), "ws", config.WsAddress);

        var background = new[] { udp.ServeAsync(stop), sessions.RunSweeperAsync(stop), sessions.RunReliabilityAsync(stop), collector.RunAsync(writer, stop) };
        await WaitForStopAsync(stop);
        await webSocket.StopAsync();
        await Task.WhenAll(background);
    }

    private static async Task WaitForStopAsync(CancellationToken stop)
    {
        try
        {
            await Task.Delay(Timeout.Infinite, stop);
        }
        catch (OperationCanceledException)
        {
            Log.Info("server stopping");
        }
    }

    // The GC mode is part of every result. See the README of this folder.
    private static void LogStart(Config config)
    {
        Log.Info(
            "server starting",
            "lang", config.Lang,
            "scenario", config.Scenario,
            "udp", config.UdpAddress,
            "ws", config.WsAddress,
            "metrics", config.MetricsPath,
            "runtime", RuntimeInformation.FrameworkDescription,
            "processors", Environment.ProcessorCount,
            "gc_server", GCSettings.IsServerGC,
            "gc_latency_mode", GCSettings.LatencyMode.ToString());
    }
}
