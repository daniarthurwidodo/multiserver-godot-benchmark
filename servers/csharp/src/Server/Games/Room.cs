using MpBench.Match;
using MpBench.Protocol;

namespace MpBench.Games;

// Sends every ping to every member of the room, including the sender, in the order of the joins.
public sealed class Room(IPlayerOutput output) : IGame
{
    private const string ReasonPayloadTooShort = "room ping payload shorter than the sender session";
    private readonly List<uint> members = [];

    public void OnJoin(uint player) => members.Add(player);

    public void OnLeave(uint player) => members.Remove(player);

    public void OnPacket(uint player, Packet packet, long recvAt)
    {
        if (packet.Type != MessageType.Ping) return;
        if (packet.Payload.Length < Constants.RoomSenderBytes)
        {
            output.Reject(player, ReasonPayloadTooShort);
            return;
        }
        var message = new Packet { Type = MessageType.Ping, ClientTime = packet.ClientTime, Payload = packet.Payload };
        foreach (uint member in members) output.Send(member, message, recvAt);
    }
}
