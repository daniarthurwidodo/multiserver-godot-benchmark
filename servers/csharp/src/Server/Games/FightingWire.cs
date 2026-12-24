using System.Buffers.Binary;
using MpBench.Protocol;

namespace MpBench.Games;

// Payload layouts of the fighting messages. See protocol/SPEC.md "Fighting flow".
internal static class FightingWire
{
    public const int ChecksumBytes = KindBytes + 2 * U32Bytes;
    public const int ResultBytes = 1 + 2 * U32Bytes;
    public const byte ResultSame = 0;
    public const byte ResultDifferent = 1;
    private const int U32Bytes = 4;
    private const int KindBytes = 1;
    private const int ButtonsBytes = 2;
    private const int InputHeaderBytes = U32Bytes + 1;
    private const int InputMinBytes = InputHeaderBytes + ButtonsBytes;

    public static bool IsValidInput(ReadOnlySpan<byte> payload)
    {
        if (payload.Length < InputMinBytes) return false;
        int count = payload[U32Bytes];
        if (count < 1 || count > Constants.InputRedundancyMax) return false;
        return payload.Length == InputHeaderBytes + ButtonsBytes * count;
    }

    public static Packet ReliableEvent(byte[] payload) =>
        new() { Type = MessageType.Event, Flags = Constants.FlagReliable, Payload = payload };

    public static byte[] MatchStartPayload(int slot, uint seed)
    {
        var payload = new byte[KindBytes + 1 + U32Bytes];
        payload[0] = (byte)EventKind.MatchStart;
        payload[1] = (byte)slot;
        BinaryPrimitives.WriteUInt32LittleEndian(payload.AsSpan(KindBytes + 1), seed);
        return payload;
    }

    public static byte[] DesyncPayload(uint frame)
    {
        var payload = new byte[KindBytes + U32Bytes];
        payload[0] = (byte)EventKind.Desync;
        BinaryPrimitives.WriteUInt32LittleEndian(payload.AsSpan(KindBytes), frame);
        return payload;
    }

    public static byte[] ResultReplyPayload(byte status, byte[] first) => [status, .. first];

    // Reads frame and hash from a checksum event payload of the right size.
    public static (uint Frame, uint Hash) ChecksumFields(ReadOnlySpan<byte> payload) =>
        (BinaryPrimitives.ReadUInt32LittleEndian(payload[KindBytes..]), BinaryPrimitives.ReadUInt32LittleEndian(payload[(KindBytes + U32Bytes)..]));
}
