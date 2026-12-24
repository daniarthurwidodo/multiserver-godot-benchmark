using MpBench.Match;
using MpBench.Protocol;
using MpBench.Session;

namespace MpBench.App;

// Lets the games send packets through the sessions. Only App knows both modules.
public sealed class SessionOutput(SessionManager sessions) : IPlayerOutput
{
    public void Send(uint player, in Packet packet, long recvAt) => sessions.Send(player, packet, recvAt);

    public void Reject(uint player, string reason) => sessions.Reject(player, reason);
}
