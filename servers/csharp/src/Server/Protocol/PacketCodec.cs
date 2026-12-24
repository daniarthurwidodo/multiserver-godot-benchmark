using System.Buffers.Binary;

namespace MpBench.Protocol;

// Header layout of protocol/SPEC.md section 1. All integers are little-endian.
public static class PacketCodec
{
    private const int OffsetVersion = 0;
    private const int OffsetType = 1;
    private const int OffsetFlags = 2;
    private const int OffsetSession = 3;
    private const int OffsetSeq = 7;
    private const int OffsetAck = 11;
    private const int OffsetAckBits = 15;
    private const int OffsetClientTime = 19;
    private const int OffsetProcUs = 27;
    private const byte FirstMessageType = (byte)MessageType.Join;
    private const byte LastMessageType = (byte)MessageType.Result;

    // The payload is a copy: the caller may reuse data.
    public static PacketError Decode(ReadOnlySpan<byte> data, out Packet packet)
    {
        packet = default;
        if (data.Length < Constants.HeaderBytes) return PacketError.TooShort;
        if (data.Length > Constants.MaxPacketBytes) return PacketError.TooLarge;
        int payloadLength = data.Length - Constants.HeaderBytes;
        var error = ValidateHeader(data[OffsetVersion], data[OffsetType], data[OffsetFlags], payloadLength);
        if (error != PacketError.None) return error;
        packet = new Packet
        {
            Version = data[OffsetVersion],
            Type = (MessageType)data[OffsetType],
            Flags = data[OffsetFlags],
            Session = BinaryPrimitives.ReadUInt32LittleEndian(data[OffsetSession..]),
            Seq = BinaryPrimitives.ReadUInt32LittleEndian(data[OffsetSeq..]),
            Ack = BinaryPrimitives.ReadUInt32LittleEndian(data[OffsetAck..]),
            AckBits = BinaryPrimitives.ReadUInt32LittleEndian(data[OffsetAckBits..]),
            ClientTime = BinaryPrimitives.ReadUInt64LittleEndian(data[OffsetClientTime..]),
            ServerProcUs = BinaryPrimitives.ReadUInt32LittleEndian(data[OffsetProcUs..]),
            Payload = data[Constants.HeaderBytes..].ToArray(),
        };
        return PacketError.None;
    }

    // destination must hold the header and the payload.
    public static PacketError Encode(in Packet packet, Span<byte> destination, out int length)
    {
        length = 0;
        var payload = packet.Payload.Span;
        var error = ValidateHeader(packet.Version, (byte)packet.Type, packet.Flags, payload.Length);
        if (error != PacketError.None) return error;
        destination[OffsetVersion] = packet.Version;
        destination[OffsetType] = (byte)packet.Type;
        destination[OffsetFlags] = packet.Flags;
        BinaryPrimitives.WriteUInt32LittleEndian(destination[OffsetSession..], packet.Session);
        BinaryPrimitives.WriteUInt32LittleEndian(destination[OffsetSeq..], packet.Seq);
        BinaryPrimitives.WriteUInt32LittleEndian(destination[OffsetAck..], packet.Ack);
        BinaryPrimitives.WriteUInt32LittleEndian(destination[OffsetAckBits..], packet.AckBits);
        BinaryPrimitives.WriteUInt64LittleEndian(destination[OffsetClientTime..], packet.ClientTime);
        BinaryPrimitives.WriteUInt32LittleEndian(destination[OffsetProcUs..], packet.ServerProcUs);
        payload.CopyTo(destination[Constants.HeaderBytes..]);
        length = Constants.HeaderBytes + payload.Length;
        return PacketError.None;
    }

    private static PacketError ValidateHeader(byte version, byte type, byte flags, int payloadLength)
    {
        if (version != Constants.Version) return PacketError.Version;
        if (type < FirstMessageType || type > LastMessageType) return PacketError.Type;
        if ((flags & ~Constants.AllowedFlags) != 0) return PacketError.Flags;
        if (payloadLength > Constants.MaxPayloadBytes) return PacketError.TooLarge;
        if (type == (byte)MessageType.Join && payloadLength != Constants.JoinPayloadBytes) return PacketError.Payload;
        if (type == (byte)MessageType.Welcome && payloadLength != 0) return PacketError.Payload;
        return PacketError.None;
    }
}
