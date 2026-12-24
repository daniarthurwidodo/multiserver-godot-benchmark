using MpBench.Protocol;

namespace MpBench.Match;

// The rule set of one match. Only the reader task of the match calls it.
public interface IGame
{
    void OnJoin(uint player);

    void OnLeave(uint player);

    void OnPacket(uint player, Packet packet, long recvAt);
}

public interface IPlayerOutput
{
    // recvAt is the arrival stamp of the packet that caused the reply, or 0 if there is none.
    void Send(uint player, in Packet packet, long recvAt);

    // Drops a packet of the player for the reason and counts one error.
    void Reject(uint player, string reason);
}
