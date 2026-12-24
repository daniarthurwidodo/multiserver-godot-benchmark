package mpbench.transport;

/** One remote peer. A UDP peer is an address. A WebSocket peer is a connection. */
public interface Conn {
    /** The remote address as text, for logs. */
    String remote();

    /** Two Conn objects with equal keys are the same peer. */
    Object key();

    /** True when the transport can lose or repeat packets (UDP). Then the session needs the reliability layer. */
    default boolean isLossy() {
        return false;
    }

    /** Queues the packet for writing. A failed write goes to {@link Handler#onSendFailed}. */
    void send(byte[] data);

    void close();
}
