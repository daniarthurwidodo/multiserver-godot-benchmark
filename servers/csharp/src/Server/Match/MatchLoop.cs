using System.Threading.Channels;
using MpBench.Logging;
using MpBench.Protocol;

namespace MpBench.Match;

// Runs the game of one match. One reader task reads the inbox, so the game needs no locks.
public sealed class MatchLoop
{
    public const int InboxLimit = 256;

    private enum EventKind
    {
        Packet,
        Join,
        Leave,
    }

    private readonly record struct InboxItem(EventKind Kind, uint Player, Packet Packet, long RecvAt);

    private readonly IGame game;
    private readonly Channel<InboxItem> inbox = Channel.CreateUnbounded<InboxItem>(
        new UnboundedChannelOptions { SingleReader = true });
    private int queuedPackets;

    private MatchLoop(IGame game) => this.game = game;

    // Starts the reader task.
    public static MatchLoop Start(IGame game)
    {
        var loop = new MatchLoop(game);
        _ = loop.RunAsync();
        return loop;
    }

    // Queues a packet without waiting. Returns false when the inbox is full or the match has stopped.
    public bool Deliver(uint player, Packet packet, long recvAt)
    {
        var item = new InboxItem(EventKind.Packet, player, packet, recvAt);
        if (Interlocked.Increment(ref queuedPackets) <= InboxLimit && inbox.Writer.TryWrite(item)) return true;
        Interlocked.Decrement(ref queuedPackets);
        return false;
    }

    // A join or leave is never dropped for a full inbox.
    public void Join(uint player) => inbox.Writer.TryWrite(new InboxItem(EventKind.Join, player, default, 0));

    public void Leave(uint player) => inbox.Writer.TryWrite(new InboxItem(EventKind.Leave, player, default, 0));

    // The reader task ends after it has handled the items that are already in the inbox.
    public void Stop() => inbox.Writer.TryComplete();

    private async Task RunAsync()
    {
        await foreach (var item in inbox.Reader.ReadAllAsync())
        {
            if (item.Kind == EventKind.Packet) Interlocked.Decrement(ref queuedPackets);
            Dispatch(item);
        }
    }

    private void Dispatch(InboxItem item)
    {
        try
        {
            switch (item.Kind)
            {
                case EventKind.Join: game.OnJoin(item.Player); break;
                case EventKind.Leave: game.OnLeave(item.Player); break;
                default: game.OnPacket(item.Player, item.Packet, item.RecvAt); break;
            }
        }
        catch (Exception error)
        {
            Log.Error("game failed", "player", item.Player, "error", error.ToString());
        }
    }
}
