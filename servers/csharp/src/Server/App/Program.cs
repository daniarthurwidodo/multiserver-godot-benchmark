using System.Runtime.InteropServices;
using MpBench.Logging;

namespace MpBench.App;

public static class Program
{
    private const string ServiceName = "csharp-server";
    private const int ExitFailure = 1;

    public static async Task<int> Main(string[] args)
    {
        Config config;
        try
        {
            config = CommandLine.Parse(args);
            Log.Configure(ServiceName, config.LogLevel);
        }
        catch (ArgumentException error)
        {
            Log.Configure(ServiceName, CommandLine.DefaultLogLevel);
            Log.Error("bad flag", "error", error.Message);
            return ExitFailure;
        }
        using var stop = new CancellationTokenSource();
        using var onTerminate = PosixSignalRegistration.Create(PosixSignal.SIGTERM, context => RequestStop(context, stop));
        using var onInterrupt = PosixSignalRegistration.Create(PosixSignal.SIGINT, context => RequestStop(context, stop));
        try
        {
            await ServerRunner.RunAsync(config, stop.Token);
            return 0;
        }
        catch (Exception error)
        {
            Log.Error("server failed", "error", error.Message);
            return ExitFailure;
        }
    }

    private static void RequestStop(PosixSignalContext context, CancellationTokenSource stop)
    {
        context.Cancel = true;
        stop.Cancel();
    }
}
