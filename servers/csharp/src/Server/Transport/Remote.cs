using System.Buffers.Binary;
using System.Net;
using System.Net.Sockets;

namespace MpBench.Transport;

// The address of a peer. An IPv4 address is stored in its IPv6 form, so one peer has one key on every socket.
public readonly record struct Remote(UInt128 Address, ushort Port)
{
    private const int SocketAddressPortOffset = 2;
    private const int SocketAddressIPv4Offset = 4;
    private const int SocketAddressIPv6Offset = 8;
    private const int IPv4Bytes = 4;
    private const int IPv6Bytes = 16;

    public static Remote From(IPAddress address, int port)
    {
        Span<byte> bytes = stackalloc byte[IPv6Bytes];
        address.MapToIPv6().TryWriteBytes(bytes, out _);
        return new Remote(BinaryPrimitives.ReadUInt128BigEndian(bytes), (ushort)port);
    }

    public static bool TryFrom(SocketAddress socketAddress, out Remote remote)
    {
        remote = default;
        var bytes = socketAddress.Buffer.Span;
        ushort port = BinaryPrimitives.ReadUInt16BigEndian(bytes[SocketAddressPortOffset..]);
        if (socketAddress.Family == AddressFamily.InterNetworkV6)
        {
            remote = new Remote(BinaryPrimitives.ReadUInt128BigEndian(bytes[SocketAddressIPv6Offset..]), port);
            return true;
        }
        if (socketAddress.Family != AddressFamily.InterNetwork) return false;
        remote = From(new IPAddress(bytes.Slice(SocketAddressIPv4Offset, IPv4Bytes)), port);
        return true;
    }

    public override string ToString()
    {
        Span<byte> bytes = stackalloc byte[IPv6Bytes];
        BinaryPrimitives.WriteUInt128BigEndian(bytes, Address);
        var address = new IPAddress(bytes);
        return new IPEndPoint(address.IsIPv4MappedToIPv6 ? address.MapToIPv4() : address, Port).ToString();
    }
}
