using System.Net.WebSockets;
using System.Threading.Channels;
using MpBench.Logging;

namespace MpBench.Transport;

// One WebSocket connection. Send does not wait: it queues the frame. A send loop writes the frames one at a time.
internal sealed class WebSocketPeer : IConn
{
    private const int MaxQueuedBytes = 256 * 1024;

    private readonly Channel<byte[]> outbound = Channel.CreateUnbounded<byte[]>(
        new UnboundedChannelOptions { SingleReader = true });
    private long queuedBytes;

    public WebSocketPeer(WebSocket socket, Remote remote)
    {
        Socket = socket;
        Remote = remote;
    }

    public WebSocket Socket { get; }

    public Remote Remote { get; }

    public bool IsLossy => false;

    public void Send(ReadOnlySpan<byte> data)
    {
        var frame = data.ToArray();
        if (Interlocked.Add(ref queuedBytes, frame.Length) > MaxQueuedBytes)
        {
            Close();
            throw new InvalidOperationException($"output queue is above {MaxQueuedBytes} bytes");
        }
        if (!outbound.Writer.TryWrite(frame)) throw new ObjectDisposedException(nameof(WebSocketPeer));
    }

    // Aborts without the close handshake, so a slow peer cannot block the caller.
    public void Close()
    {
        outbound.Writer.TryComplete();
        Socket.Abort();
    }

    public async Task RunSendLoopAsync()
    {
        try
        {
            await foreach (var frame in outbound.Reader.ReadAllAsync())
            {
                await Socket.SendAsync(frame, WebSocketMessageType.Binary, true, CancellationToken.None);
                Interlocked.Add(ref queuedBytes, -frame.Length);
            }
        }
        catch (Exception error) when (error is WebSocketException or ObjectDisposedException or InvalidOperationException)
        {
            Log.Debug("WebSocket send loop ended", "remote", Remote.ToString(), "error", error.Message);
            Close();
        }
    }
}
