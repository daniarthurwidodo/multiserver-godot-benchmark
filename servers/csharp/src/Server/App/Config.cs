namespace MpBench.App;

public sealed record Config
{
    public string Lang { get; init; } = CommandLine.DefaultLang;
    public string Scenario { get; init; } = CommandLine.DefaultScenario;
    public string UdpAddress { get; init; } = CommandLine.DefaultUdpAddress;
    public string WsAddress { get; init; } = CommandLine.DefaultWsAddress;
    public string MetricsPath { get; init; } = CommandLine.DefaultMetricsPath;
    public string LogLevel { get; init; } = CommandLine.DefaultLogLevel;
}
