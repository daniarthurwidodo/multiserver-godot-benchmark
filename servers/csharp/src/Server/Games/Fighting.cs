using MpBench.Match;
using MpBench.Protocol;

namespace MpBench.Games;

// Relays inputs between two players and compares their checksums and results. It does not simulate the game.
public sealed class Fighting : IGame
{
    public const int MaxWaitingFrames = 8;
    private const string ReasonInvalidInput = "fighting input payload is not valid";
    private const string ReasonInvalidChecksum = "fighting checksum payload is not valid";
    private const string ReasonInvalidResult = "fighting result payload is not valid";
    private const string ReasonEmptyEvent = "fighting event has no kind byte";
    private const string ReasonUnknownEvent = "fighting event kind is not accepted from a client";

    private sealed class Seat(uint id)
    {
        public uint Id { get; } = id;
        public bool IsPresent { get; set; } = true;
    }

    private readonly record struct ChecksumEntry(uint Frame, uint Hash, int Slot);

    // One packet with the slot of its sender.
    private readonly record struct Message(int Slot, uint Player, Packet Packet, long RecvAt);

    private readonly IPlayerOutput output;
    private readonly Action onDesync;
    private readonly uint seed;
    private readonly List<Seat> seats = [];
    private readonly List<ChecksumEntry> waiting = [];
    private readonly byte[]?[] results = new byte[Constants.FightingPlayers][];
    private readonly Dictionary<MessageType, Action<Message>> typeHandlers;
    private readonly Dictionary<byte, Action<Message>> eventHandlers;
    private bool isResultSent;

    // The seed is the match ID XOR the xorshift32 seed. onDesync counts one checksum or result mismatch.
    public Fighting(IPlayerOutput output, Action onDesync, uint matchId)
    {
        this.output = output;
        this.onDesync = onDesync;
        seed = matchId ^ Constants.Xorshift32Seed;
        typeHandlers = new()
        {
            [MessageType.Input] = OnInput,
            [MessageType.Event] = OnEvent,
            [MessageType.Result] = OnResult,
        };
        eventHandlers = new()
        {
            [(byte)EventKind.Checksum] = OnChecksum,
            [(byte)EventKind.Ack] = _ => { },
        };
    }

    public void OnJoin(uint player)
    {
        if (seats.Count >= Constants.FightingPlayers) return;
        seats.Add(new Seat(player));
        if (seats.Count == Constants.FightingPlayers) StartMatch();
    }

    public void OnLeave(uint player)
    {
        int slot = SlotOf(player);
        if (slot >= 0) seats[slot].IsPresent = false;
    }

    public void OnPacket(uint player, Packet packet, long recvAt)
    {
        int slot = SlotOf(player);
        if (slot < 0 || !typeHandlers.TryGetValue(packet.Type, out var handler)) return;
        handler(new Message(slot, player, packet, recvAt));
    }

    private void StartMatch()
    {
        for (int slot = 0; slot < seats.Count; slot++) SendToSlot(slot, FightingWire.ReliableEvent(FightingWire.MatchStartPayload(slot, seed)), 0);
    }

    private int SlotOf(uint player)
    {
        for (int slot = 0; slot < seats.Count; slot++)
        {
            if (seats[slot].Id == player) return slot;
        }
        return -1;
    }

    private void SendToSlot(int slot, Packet packet, long recvAt)
    {
        if (slot < 0 || slot >= seats.Count || !seats[slot].IsPresent) return;
        output.Send(seats[slot].Id, packet, recvAt);
    }

    private void Broadcast(Packet packet, Message trigger)
    {
        packet = packet with { ClientTime = trigger.Packet.ClientTime };
        for (int slot = 0; slot < seats.Count; slot++) SendToSlot(slot, packet, trigger.RecvAt);
    }

    private void OnInput(Message input)
    {
        if (!FightingWire.IsValidInput(input.Packet.Payload.Span))
        {
            output.Reject(input.Player, ReasonInvalidInput);
            return;
        }
        var relayed = new Packet { Type = MessageType.Input, ClientTime = input.Packet.ClientTime, Payload = input.Packet.Payload };
        SendToSlot(Constants.FightingPlayers - 1 - input.Slot, relayed, input.RecvAt);
    }

    private void OnEvent(Message message)
    {
        var payload = message.Packet.Payload.Span;
        if (payload.Length == 0)
        {
            output.Reject(message.Player, ReasonEmptyEvent);
            return;
        }
        if (!eventHandlers.TryGetValue(payload[0], out var handler))
        {
            output.Reject(message.Player, ReasonUnknownEvent);
            return;
        }
        handler(message);
    }

    private void OnChecksum(Message message)
    {
        var payload = message.Packet.Payload.Span;
        if (payload.Length != FightingWire.ChecksumBytes)
        {
            output.Reject(message.Player, ReasonInvalidChecksum);
            return;
        }
        var (frame, hash) = FightingWire.ChecksumFields(payload);
        int index = waiting.FindIndex(entry => entry.Frame == frame);
        if (index < 0)
        {
            HoldChecksum(new ChecksumEntry(frame, hash, message.Slot));
            return;
        }
        var first = waiting[index];
        if (first.Slot == message.Slot) return;
        waiting.RemoveAt(index);
        if (first.Hash == hash) return;
        onDesync();
        Broadcast(FightingWire.ReliableEvent(FightingWire.DesyncPayload(frame)), message);
    }

    private void HoldChecksum(ChecksumEntry entry)
    {
        waiting.Add(entry);
        if (waiting.Count > MaxWaitingFrames) waiting.RemoveAt(0);
    }

    private void OnResult(Message report)
    {
        if (report.Packet.Payload.Length != FightingWire.ResultBytes)
        {
            output.Reject(report.Player, ReasonInvalidResult);
            return;
        }
        results[report.Slot] ??= report.Packet.Payload.ToArray();
        FinishIfComplete(report);
    }

    private void FinishIfComplete(Message trigger)
    {
        var first = results[0];
        var second = results[1];
        if (first is null || second is null || isResultSent) return;
        isResultSent = true;
        byte status = FightingWire.ResultSame;
        if (!first.AsSpan().SequenceEqual(second))
        {
            status = FightingWire.ResultDifferent;
            onDesync();
        }
        var reply = new Packet { Type = MessageType.Result, Flags = Constants.FlagReliable, Payload = FightingWire.ResultReplyPayload(status, first) };
        Broadcast(reply, trigger);
    }
}
