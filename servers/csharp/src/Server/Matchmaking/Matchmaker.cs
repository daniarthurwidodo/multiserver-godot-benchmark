using System.Collections.Concurrent;
using MpBench.Logging;
using MpBench.Match;
using MpBench.Metrics;
using MpBench.Protocol;
using MpBench.Session;

namespace MpBench.Matchmaking;

// Puts players in the open match in order of arrival. The open match closes when it holds
// playersPerMatch players. The next player opens a new match. A leaving player does not free a place.
public sealed class Matchmaker : ISessionListener
{
    private const string ReasonNoMatch = "player has no match";
    private const string ReasonInboxFull = "match inbox full";

    private sealed class MatchSlot(MatchLoop loop)
    {
        public MatchLoop Loop { get; } = loop;
        public int Joined { get; set; }
        public int Present { get; set; }
    }

    private readonly object gate = new();
    private readonly ConcurrentDictionary<uint, MatchSlot> slots = new();
    private readonly Func<IGame> gameFactory;
    private readonly int playersPerMatch;
    private readonly Collector collector;
    private readonly RateLimitedLog dropped = new();
    private MatchSlot? open;

    public Matchmaker(Func<IGame> gameFactory, int playersPerMatch, Collector collector)
    {
        this.gameFactory = gameFactory;
        this.playersPerMatch = playersPerMatch;
        this.collector = collector;
    }

    // The join event is queued while the gate is held. This keeps the join order of a match equal to the order of the places.
    public void OnJoin(uint player)
    {
        lock (gate)
        {
            var target = open ??= new MatchSlot(MatchLoop.Start(gameFactory()));
            target.Joined++;
            target.Present++;
            slots[player] = target;
            if (target.Joined >= playersPerMatch) open = null;
            target.Loop.Join(player);
        }
    }

    public void OnPacket(uint player, Packet packet, long recvAt)
    {
        if (!slots.TryGetValue(player, out var found))
        {
            Drop(ReasonNoMatch, player);
            return;
        }
        if (!found.Loop.Deliver(player, packet, recvAt)) Drop(ReasonInboxFull, player);
    }

    public void OnLeave(uint player)
    {
        lock (gate)
        {
            if (!slots.TryRemove(player, out var found)) return;
            found.Present--;
            found.Loop.Leave(player);
            if (found.Present > 0) return;
            if (open == found) open = null;
            found.Loop.Stop();
        }
    }

    private void Drop(string reason, uint player)
    {
        collector.AddError();
        dropped.Warn("packet dropped", "reason", reason, "session", player);
    }
}
