using MpBench.Match;
using MpBench.Protocol;

namespace MpBench.Games;

// Sends every ping back unchanged.
public sealed class Echo(IPlayerOutput output) : IGame
{
    public void OnJoin(uint player)
    {
    }

    public void OnLeave(uint player)
    {
    }

    public void OnPacket(uint player, Packet packet, long recvAt)
    {
        if (packet.Type != MessageType.Ping) return;
        var reply = new Packet { Type = MessageType.Ping, ClientTime = packet.ClientTime, Payload = packet.Payload };
        output.Send(player, reply, recvAt);
    }
}
