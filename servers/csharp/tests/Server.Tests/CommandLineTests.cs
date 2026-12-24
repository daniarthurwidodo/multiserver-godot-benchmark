using MpBench.App;
using MpBench.Logging;

namespace MpBench.Tests;

public class CommandLineTests
{
    [Fact]
    public void DefaultsMatchTheServerContract()
    {
        var config = CommandLine.Parse([]);
        Assert.Equal(("csharp", "echo", ":9000", ":9001", "server-metrics.jsonl", "info"),
            (config.Lang, config.Scenario, config.UdpAddress, config.WsAddress, config.MetricsPath, config.LogLevel));
    }

    [Fact]
    public void ReadsSingleDashFlagsWithSpaceOrEquals()
    {
        var config = CommandLine.Parse(["-scenario", "room", "-udp", ":9000", "-ws=:9001", "--metrics", "/m/s.jsonl", "-log-level", "debug", "-lang", "x"]);
        Assert.Equal(("x", "room", ":9000", ":9001", "/m/s.jsonl", "debug"),
            (config.Lang, config.Scenario, config.UdpAddress, config.WsAddress, config.MetricsPath, config.LogLevel));
    }

    [Theory]
    [InlineData("-nope", "1")]
    [InlineData("scenario", "room")]
    [InlineData("-scenario")]
    public void RejectsBadFlags(params string[] args)
    {
        Assert.Throws<ArgumentException>(() => CommandLine.Parse(args));
    }

    [Theory]
    [InlineData(":9000")]
    [InlineData("127.0.0.1:9000")]
    [InlineData("[::1]:9000")]
    public void ParsesListenAddresses(string text)
    {
        Assert.Equal(9000, ListenAddress.Parse(text).Port);
    }

    [Fact]
    public void RateLimiterPassesFiveLinesThenCountsTheRest()
    {
        var limiter = new RateLimitedLog();
        for (int line = 0; line < RateLimitedLog.MaxLinesPerWindow; line++) Assert.True(limiter.TryTake(out _));
        Assert.False(limiter.TryTake(out _));
        Assert.False(limiter.TryTake(out _));
        Thread.Sleep(1100);
        Assert.True(limiter.TryTake(out int suppressed));
        Assert.Equal(2, suppressed);
    }

    [Fact]
    public void UnknownScenarioIsNotAvailable()
    {
        Assert.False(ScenarioSetups.TryGet("racing", out _, out _));
        Assert.False(ScenarioSetups.TryGet("nope", out _, out _));
        Assert.True(ScenarioSetups.TryGet("fighting", out _, out var fighting));
        Assert.Equal(2, fighting.PlayersPerMatch);
        Assert.True(ScenarioSetups.TryGet("room", out _, out var setup));
        Assert.Equal(50, setup.PlayersPerMatch);
    }
}
