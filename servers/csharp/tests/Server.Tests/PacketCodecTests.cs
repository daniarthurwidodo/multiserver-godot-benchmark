using System.Text.Json;
using MpBench.Protocol;

namespace MpBench.Tests;

public class PacketCodecTests
{
    private static readonly Dictionary<string, PacketError> ErrorsByVectorName = new()
    {
        ["too_short"] = PacketError.TooShort,
        ["too_large"] = PacketError.TooLarge,
        ["version"] = PacketError.Version,
        ["type"] = PacketError.Type,
        ["flags"] = PacketError.Flags,
        ["payload"] = PacketError.Payload,
    };

    private static readonly Dictionary<string, MessageType> TypesByVectorName = new()
    {
        ["join"] = MessageType.Join,
        ["welcome"] = MessageType.Welcome,
        ["input"] = MessageType.Input,
        ["snapshot"] = MessageType.Snapshot,
        ["event"] = MessageType.Event,
        ["ping"] = MessageType.Ping,
        ["result"] = MessageType.Result,
    };

    public static IEnumerable<object[]> VectorNames()
    {
        using var document = JsonDocument.Parse(File.ReadAllText(RepoPaths.Vectors));
        foreach (var vector in document.RootElement.EnumerateArray()) yield return [vector.GetProperty("name").GetString()!];
    }

    [Fact]
    public void VectorFileHasTheKnownCount()
    {
        Assert.Equal(23, VectorNames().Count());
    }

    [Theory]
    [MemberData(nameof(VectorNames))]
    public void MatchesVector(string name)
    {
        using var document = JsonDocument.Parse(File.ReadAllText(RepoPaths.Vectors));
        var vector = document.RootElement.EnumerateArray().Single(item => item.GetProperty("name").GetString() == name);
        byte[] wire = Convert.FromHexString(vector.GetProperty("hex").GetString()!);
        if (vector.GetProperty("valid").GetBoolean()) AssertValid(vector.GetProperty("packet"), wire);
        else Assert.Equal(ErrorsByVectorName[vector.GetProperty("error").GetString()!], PacketCodec.Decode(wire, out _));
    }

    private static void AssertValid(JsonElement expected, byte[] wire)
    {
        Assert.Equal(PacketError.None, PacketCodec.Decode(wire, out var packet));
        Assert.Equal(expected.GetProperty("version").GetByte(), packet.Version);
        Assert.Equal(TypesByVectorName[expected.GetProperty("type").GetString()!], packet.Type);
        Assert.Equal(expected.GetProperty("flags").GetByte(), packet.Flags);
        Assert.Equal(expected.GetProperty("session").GetUInt32(), packet.Session);
        Assert.Equal(expected.GetProperty("seq").GetUInt32(), packet.Seq);
        Assert.Equal(expected.GetProperty("ack").GetUInt32(), packet.Ack);
        Assert.Equal(expected.GetProperty("ack_bits").GetUInt32(), packet.AckBits);
        Assert.Equal(ulong.Parse(expected.GetProperty("client_time").GetString()!), packet.ClientTime);
        Assert.Equal(expected.GetProperty("server_proc_us").GetUInt32(), packet.ServerProcUs);
        Assert.Equal(expected.GetProperty("payload_hex").GetString(), Convert.ToHexString(packet.Payload.Span).ToLowerInvariant());

        var buffer = new byte[Constants.MaxPacketBytes];
        Assert.Equal(PacketError.None, PacketCodec.Encode(packet, buffer, out int length));
        Assert.Equal(wire, buffer[..length]);
    }

    [Fact]
    public void DecodeCopiesThePayload()
    {
        byte[] wire = Convert.FromHexString("0106002a000000030000000000000000000000030000000000000000000000deadbeef");
        PacketCodec.Decode(wire, out var packet);
        wire[^1] = 0;
        Assert.Equal(0xEF, packet.Payload.Span[^1]);
    }

    [Fact]
    public void ConstantsMatchTheJsonFile()
    {
        using var document = JsonDocument.Parse(File.ReadAllText(RepoPaths.ConstantsJson));
        var root = document.RootElement;
        Assert.Equal(Constants.Version, root.GetProperty("protocol_version").GetInt32());
        Assert.Equal(Constants.HeaderBytes, root.GetProperty("header_bytes").GetInt32());
        Assert.Equal(Constants.MaxPacketBytes, root.GetProperty("max_packet_bytes").GetInt32());
        Assert.Equal(Constants.JoinPayloadBytes, root.GetProperty("join_payload_bytes").GetInt32());
        Assert.Equal(Constants.RoomSize, root.GetProperty("room_size").GetInt32());
        Assert.Equal(Constants.RoomSenderBytes, root.GetProperty("room_sender_bytes").GetInt32());
        Assert.Equal(Constants.FightingPlayers, root.GetProperty("fighting_players").GetInt32());
        Assert.Equal(Constants.InputRedundancyMax, root.GetProperty("input_redundancy_max").GetInt32());
        Assert.Equal(Constants.RetransmitMs, root.GetProperty("retransmit_ms").GetInt32());
        Assert.Equal(Constants.RetransmitAttempts, root.GetProperty("retransmit_attempts").GetInt32());
        Assert.Equal(Constants.AckDelayMs, root.GetProperty("ack_delay_ms").GetInt32());
        Assert.Equal(Constants.Xorshift32Seed, root.GetProperty("xorshift32_seed").GetUInt32());
        var kinds = root.GetProperty("event_kinds");
        Assert.Equal((int)EventKind.MatchStart, kinds.GetProperty("match_start").GetInt32());
        Assert.Equal((int)EventKind.Checksum, kinds.GetProperty("checksum").GetInt32());
        Assert.Equal((int)EventKind.Desync, kinds.GetProperty("desync").GetInt32());
        Assert.Equal((int)EventKind.Ack, kinds.GetProperty("ack").GetInt32());
        Assert.Equal(Constants.FlagReliable, root.GetProperty("flags").GetProperty("reliable").GetInt32());
        Assert.Equal(Constants.FlagFragment, root.GetProperty("flags").GetProperty("fragment").GetInt32());
        foreach (var type in root.GetProperty("message_types").EnumerateObject())
        {
            Assert.Equal(type.Value.GetInt32(), (int)TypesByVectorName[type.Name]);
        }
        Assert.Equal((int)Scenario.Echo, root.GetProperty("scenarios").GetProperty("echo").GetInt32());
        Assert.Equal((int)Scenario.Room, root.GetProperty("scenarios").GetProperty("room").GetInt32());
        Assert.Equal(MpBench.Metrics.Histogram.SubBuckets, root.GetProperty("histogram_sub_buckets").GetInt32());
    }
}
