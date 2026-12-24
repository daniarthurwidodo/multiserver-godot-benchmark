using System.Net;
using System.Net.Sockets;

namespace MpBench.App;

public static class ListenAddress
{
    // Reads ":9000", "127.0.0.1:9000" or "[::1]:9000". A missing host means every interface.
    public static IPEndPoint Parse(string text)
    {
        int separator = text.LastIndexOf(':');
        if (separator < 0) throw new ArgumentException($"address \"{text}\" must have the form host:port");
        if (!ushort.TryParse(text[(separator + 1)..], out ushort port)) throw new ArgumentException($"address \"{text}\" has a bad port");
        string host = text[..separator].Trim('[', ']');
        if (host.Length == 0) return new IPEndPoint(Socket.OSSupportsIPv6 ? IPAddress.IPv6Any : IPAddress.Any, port);
        if (!IPAddress.TryParse(host, out var address)) throw new ArgumentException($"address \"{text}\" has a bad host");
        return new IPEndPoint(address, port);
    }
}
