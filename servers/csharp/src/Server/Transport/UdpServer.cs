using System.Net;
using System.Net.Sockets;
using MpBench.Logging;
using MpBench.Metrics;
using MpBench.Protocol;

namespace MpBench.Transport;

public sealed class UdpServer : IDisposable
{
    private const int SocketBufferBytes = 4 << 20;
    private static readonly TimeSpan ReadRetryDelay = TimeSpan.FromMilliseconds(10);
    private const int ReceiveFailed = -1;

    private readonly Socket socket;
    private readonly ITransportHandler handler;

    private UdpServer(Socket socket, ITransportHandler handler)
    {
        this.socket = socket;
        this.handler = handler;
    }

    public EndPoint? LocalEndPoint => socket.LocalEndPoint;

    public static UdpServer Listen(IPEndPoint endpoint, ITransportHandler handler)
    {
        var socket = new Socket(endpoint.AddressFamily, SocketType.Dgram, ProtocolType.Udp);
        try
        {
            if (endpoint.Address.Equals(IPAddress.IPv6Any)) socket.DualMode = true;
            socket.ReceiveBufferSize = SocketBufferBytes;
            socket.SendBufferSize = SocketBufferBytes;
            socket.Bind(endpoint);
        }
        catch
        {
            socket.Dispose();
            throw;
        }
        return new UdpServer(socket, handler);
    }

    public void Dispose() => socket.Dispose();

    // Reads datagrams until stop or until the socket closes. One byte more than the maximum
    // lets the decoder see an oversize packet.
    public async Task ServeAsync(CancellationToken stop)
    {
        try
        {
            await ReceiveLoopAsync(stop);
        }
        catch (OperationCanceledException)
        {
            Log.Debug("UDP server stopped");
        }
    }

    private async Task ReceiveLoopAsync(CancellationToken stop)
    {
        var buffer = new byte[Constants.MaxPacketBytes + 1];
        while (!stop.IsCancellationRequested)
        {
            var address = new SocketAddress(socket.AddressFamily);
            int size = await ReceiveAsync(buffer, address, stop);
            if (size == ReceiveFailed) continue;
            Dispatch(address, buffer.AsSpan(0, size));
        }
    }

    private async Task<int> ReceiveAsync(byte[] buffer, SocketAddress address, CancellationToken stop)
    {
        try
        {
            return await socket.ReceiveFromAsync(buffer, SocketFlags.None, address, stop);
        }
        catch (Exception error) when (error is OperationCanceledException or ObjectDisposedException)
        {
            throw new OperationCanceledException(stop);
        }
        catch (SocketException error)
        {
            Log.Warn("UDP read failed", "error", error.Message);
            await Task.Delay(ReadRetryDelay, stop);
            return ReceiveFailed;
        }
    }

    private void Dispatch(SocketAddress address, ReadOnlySpan<byte> data)
    {
        long receivedAt = Clock.Now();
        if (!Remote.TryFrom(address, out var remote)) return;
        try
        {
            handler.OnPacket(new UdpPeer(socket, address, remote), data, receivedAt);
        }
        catch (Exception error)
        {
            Log.Error("handle UDP packet failed", "remote", remote.ToString(), "error", error.ToString());
        }
    }

    private sealed class UdpPeer(Socket socket, SocketAddress address, Remote remote) : IConn
    {
        public Remote Remote { get; } = remote;

        public bool IsLossy => true;

        public void Send(ReadOnlySpan<byte> data) => socket.SendTo(data, SocketFlags.None, address);

        public void Close()
        {
        }
    }
}
