using System.Net;
using System.Net.WebSockets;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;
using MpBench.Logging;
using MpBench.Metrics;
using MpBench.Protocol;

namespace MpBench.Transport;

// Kestrel with the WebSocket middleware. Path /ws is the game socket. Path /healthz answers 200.
public sealed class WebSocketServer : IAsyncDisposable
{
    public const string PathWebSocket = "/ws";
    public const string PathHealth = "/healthz";
    private static readonly TimeSpan IdleReadTimeout = TimeSpan.FromSeconds(30);
    private static readonly TimeSpan ShutdownTimeout = TimeSpan.FromSeconds(5);
    private const string ReasonText = "text WebSocket frame";
    private const string ReasonOversize = "WebSocket frame above the maximum";

    private enum FrameKind
    {
        Binary,
        Text,
        Oversize,
        Closed,
    }

    private readonly record struct Frame(FrameKind Kind, int Length);

    private readonly WebApplication app;
    private readonly ITransportHandler handler;
    private readonly CancellationTokenSource stopping = new();

    private WebSocketServer(WebApplication app, ITransportHandler handler)
    {
        this.app = app;
        this.handler = handler;
    }

    public static WebSocketServer Create(IPEndPoint endpoint, ITransportHandler handler)
    {
        var builder = WebApplication.CreateSlimBuilder();
        builder.Logging.ClearProviders();
        builder.Logging.AddProvider(new HostLoggerProvider());
        builder.WebHost.ConfigureKestrel(options =>
        {
            options.AddServerHeader = false;
            options.Listen(endpoint);
        });
        builder.Services.Configure<HostOptions>(options => options.ShutdownTimeout = ShutdownTimeout);
        var app = builder.Build();
        var server = new WebSocketServer(app, handler);
        app.UseWebSockets();
        app.MapGet(PathHealth, () => Results.Ok());
        app.MapGet(PathWebSocket, server.AcceptAsync);
        return server;
    }

    public Task StartAsync() => app.StartAsync();

    public async Task StopAsync()
    {
        await stopping.CancelAsync();
        await app.StopAsync();
    }

    public async ValueTask DisposeAsync()
    {
        stopping.Dispose();
        await app.DisposeAsync();
    }

    private async Task AcceptAsync(HttpContext context)
    {
        var address = context.Connection.RemoteIpAddress;
        if (!context.WebSockets.IsWebSocketRequest || address is null)
        {
            context.Response.StatusCode = StatusCodes.Status400BadRequest;
            return;
        }
        using var socket = await context.WebSockets.AcceptWebSocketAsync();
        var peer = new WebSocketPeer(socket, Remote.From(address, context.Connection.RemotePort));
        var sendLoop = peer.RunSendLoopAsync();
        try
        {
            await ReadLoopAsync(peer, context.RequestAborted);
        }
        finally
        {
            handler.OnClose(peer);
            peer.Close();
            await sendLoop;
        }
    }

    private async Task ReadLoopAsync(WebSocketPeer peer, CancellationToken aborted)
    {
        var buffer = new byte[Constants.MaxPacketBytes + 1];
        using var idle = CancellationTokenSource.CreateLinkedTokenSource(aborted, stopping.Token);
        while (true)
        {
            idle.CancelAfter(IdleReadTimeout);
            var frame = await ReadFrameAsync(peer, buffer, idle.Token);
            if (frame.Kind == FrameKind.Closed) return;
            if (frame.Kind == FrameKind.Oversize)
            {
                handler.OnInvalid(peer, ReasonOversize);
                return;
            }
            if (frame.Kind == FrameKind.Text) handler.OnInvalid(peer, ReasonText);
            else Dispatch(peer, buffer.AsSpan(0, frame.Length));
        }
    }

    private void Dispatch(WebSocketPeer peer, ReadOnlySpan<byte> data)
    {
        long receivedAt = Clock.Now();
        try
        {
            handler.OnPacket(peer, data, receivedAt);
        }
        catch (Exception error)
        {
            Log.Error("handle WebSocket packet failed", "remote", peer.Remote.ToString(), "error", error.ToString());
        }
    }

    // A message of exactly one byte above the maximum reaches the decoder, which rejects it.
    // A longer message does not fit the buffer.
    private static async Task<Frame> ReadFrameAsync(WebSocketPeer peer, byte[] buffer, CancellationToken token)
    {
        int length = 0;
        try
        {
            while (true)
            {
                var result = await peer.Socket.ReceiveAsync(buffer.AsMemory(length), token);
                if (result.MessageType == WebSocketMessageType.Close) return new Frame(FrameKind.Closed, 0);
                length += result.Count;
                if (result.EndOfMessage) return new Frame(FrameKindOf(result.MessageType), length);
                if (length >= buffer.Length) return new Frame(FrameKind.Oversize, length);
            }
        }
        catch (Exception error) when (error is WebSocketException or OperationCanceledException or ObjectDisposedException or IOException)
        {
            Log.Debug("WebSocket read ended", "remote", peer.Remote.ToString(), "error", error.Message);
            return new Frame(FrameKind.Closed, 0);
        }
    }

    private static FrameKind FrameKindOf(WebSocketMessageType type) =>
        type == WebSocketMessageType.Text ? FrameKind.Text : FrameKind.Binary;
}
