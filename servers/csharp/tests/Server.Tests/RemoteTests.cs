using System.Net;
using MpBench.Transport;

namespace MpBench.Tests;

public class RemoteTests
{
    [Theory]
    [InlineData("10.1.2.3", 4242)]
    [InlineData("::1", 9000)]
    [InlineData("fe80::1234:5678", 65535)]
    public void SocketAddressGivesTheSameRemoteAsTheEndpoint(string host, int port)
    {
        var endpoint = new IPEndPoint(IPAddress.Parse(host), port);
        Assert.True(Remote.TryFrom(endpoint.Serialize(), out var parsed));
        Assert.Equal(Remote.From(endpoint.Address, port), parsed);
    }

    [Fact]
    public void IPv4AndMappedIPv6AreOneRemote()
    {
        var plain = Remote.From(IPAddress.Parse("192.168.1.9"), 1234);
        var mapped = Remote.From(IPAddress.Parse("::ffff:192.168.1.9"), 1234);
        Assert.Equal(plain, mapped);
        Assert.Equal("192.168.1.9:1234", plain.ToString());
    }
}
