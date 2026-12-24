namespace MpBench.Transport;

// One remote peer. A UDP peer is an address. A WebSocket peer is a connection.
public interface IConn
{
    Remote Remote { get; }

    // True when the transport can lose or repeat packets (UDP). The reliability layer is for these peers only.
    bool IsLossy { get; }

    // Throws when the data cannot go out. The data is not valid after the call returns.
    void Send(ReadOnlySpan<byte> data);

    void Close();
}

// Receives what the transports read. It must not keep data after it returns.
public interface ITransportHandler
{
    void OnPacket(IConn from, ReadOnlySpan<byte> data, long recvAt);

    void OnInvalid(IConn from, string reason);

    void OnClose(IConn from);
}
