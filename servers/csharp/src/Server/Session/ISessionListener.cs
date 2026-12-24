using MpBench.Protocol;

namespace MpBench.Session;

// Receives the events of valid sessions. Matchmaking implements it.
public interface ISessionListener
{
    void OnJoin(uint player);

    void OnPacket(uint player, Packet packet, long recvAt);

    void OnLeave(uint player);
}
