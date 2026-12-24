package mpbench.protocol;

/** Constants of protocol/SPEC.md. The test {@code ConstantsTest} compares them with constants.json. */
public final class Protocol {
    public static final int VERSION = 1;
    public static final int HEADER_BYTES = 31;
    public static final int MAX_PACKET_BYTES = 1200;
    public static final int MAX_PAYLOAD_BYTES = MAX_PACKET_BYTES - HEADER_BYTES;
    public static final int JOIN_PAYLOAD_BYTES = 1;
    public static final int WELCOME_PAYLOAD_BYTES = 0;
    public static final int ROOM_SIZE = 50;
    /** Length of the sender session at the start of a room message. */
    public static final int ROOM_SENDER_BYTES = 4;
    public static final int FIGHTING_PLAYERS = 2;
    public static final int TICK_HZ = 60;
    public static final int INPUT_REDUNDANCY_MAX = 4;
    public static final int CHECKSUM_INTERVAL_FRAMES = 60;
    public static final int RETRANSMIT_MS = 100;
    public static final int RETRANSMIT_ATTEMPTS = 20;
    public static final int ACK_DELAY_MS = 20;
    public static final long XORSHIFT32_SEED = 2463534242L;
    public static final int FLAG_RELIABLE = 1;
    public static final int FLAG_FRAGMENT = 2;
    /** Bit 1 (fragment) is reserved and rejected in v1. */
    public static final int ALLOWED_FLAGS = FLAG_RELIABLE;
    public static final long MAX_U32 = 0xFFFF_FFFFL;
    public static final int MAX_U8 = 0xFF;

    private Protocol() {
    }
}
