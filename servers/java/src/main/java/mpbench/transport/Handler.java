package mpbench.transport;

/** Receives what the transports read. The handler owns the byte array of a packet. */
public interface Handler {
    void onPacket(Conn from, byte[] data, long recvAt);

    /** A frame that is not a binary packet. */
    void onInvalid(Conn from);

    void onClose(Conn from);

    void onSendFailed(Conn to, Throwable cause);
}
