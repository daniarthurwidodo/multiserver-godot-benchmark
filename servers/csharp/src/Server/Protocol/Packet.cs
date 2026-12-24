namespace MpBench.Protocol;

public readonly record struct Packet
{
    public byte Version { get; init; }
    public MessageType Type { get; init; }
    public byte Flags { get; init; }
    public uint Session { get; init; }
    public uint Seq { get; init; }
    public uint Ack { get; init; }
    public uint AckBits { get; init; }
    public ulong ClientTime { get; init; }
    public uint ServerProcUs { get; init; }
    public ReadOnlyMemory<byte> Payload { get; init; }
}

public enum PacketError
{
    None,
    TooShort,
    TooLarge,
    Version,
    Type,
    Flags,
    Payload,
}

public static class PacketErrors
{
    private static readonly Dictionary<PacketError, string> Messages = new()
    {
        [PacketError.TooShort] = "packet shorter than header",
        [PacketError.TooLarge] = "packet larger than maximum",
        [PacketError.Version] = "wrong protocol version",
        [PacketError.Type] = "unknown message type",
        [PacketError.Flags] = "reserved flag bit set",
        [PacketError.Payload] = "payload does not fit message type",
    };

    public static string Describe(PacketError error) => Messages.GetValueOrDefault(error, string.Empty);
}
