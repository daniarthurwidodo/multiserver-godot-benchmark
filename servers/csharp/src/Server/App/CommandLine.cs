namespace MpBench.App;

// Parses the flags in the single-dash style of the Go server: -name value or -name=value.
public static class CommandLine
{
    public const string DefaultLang = "csharp";
    public const string DefaultScenario = "echo";
    public const string DefaultUdpAddress = ":9000";
    public const string DefaultWsAddress = ":9001";
    public const string DefaultMetricsPath = "server-metrics.jsonl";
    public const string DefaultLogLevel = "info";
    private const string FlagLang = "lang";
    private const string FlagScenario = "scenario";
    private const string FlagUdp = "udp";
    private const string FlagWs = "ws";
    private const string FlagMetrics = "metrics";
    private const string FlagLogLevel = "log-level";
    private const char FlagPrefix = '-';
    private const char ValueSeparator = '=';

    private static readonly HashSet<string> KnownFlags = [FlagLang, FlagScenario, FlagUdp, FlagWs, FlagMetrics, FlagLogLevel];

    public static Config Parse(string[] args)
    {
        var values = ReadFlags(args);
        return new Config
        {
            Lang = values.GetValueOrDefault(FlagLang, DefaultLang),
            Scenario = values.GetValueOrDefault(FlagScenario, DefaultScenario),
            UdpAddress = values.GetValueOrDefault(FlagUdp, DefaultUdpAddress),
            WsAddress = values.GetValueOrDefault(FlagWs, DefaultWsAddress),
            MetricsPath = values.GetValueOrDefault(FlagMetrics, DefaultMetricsPath),
            LogLevel = values.GetValueOrDefault(FlagLogLevel, DefaultLogLevel),
        };
    }

    private static Dictionary<string, string> ReadFlags(string[] args)
    {
        var values = new Dictionary<string, string>();
        for (int index = 0; index < args.Length; index++)
        {
            var (name, inlineValue) = SplitFlag(args[index]);
            if (!KnownFlags.Contains(name)) throw new ArgumentException($"unknown flag \"{args[index]}\"");
            if (inlineValue is null && ++index >= args.Length) throw new ArgumentException($"flag \"{name}\" needs a value");
            values[name] = inlineValue ?? args[index];
        }
        return values;
    }

    private static (string Name, string? Value) SplitFlag(string argument)
    {
        if (argument.Length < 2 || argument[0] != FlagPrefix) throw new ArgumentException($"unexpected argument \"{argument}\"");
        string text = argument.TrimStart(FlagPrefix);
        int separator = text.IndexOf(ValueSeparator);
        return separator < 0 ? (text, null) : (text[..separator], text[(separator + 1)..]);
    }
}
