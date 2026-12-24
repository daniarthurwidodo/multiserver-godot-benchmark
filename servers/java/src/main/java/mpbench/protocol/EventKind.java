package mpbench.protocol;

/** The first payload byte of an event packet. See SPEC "Fighting flow" and "Reliability". */
public enum EventKind {
    MATCH_START(1),
    CHECKSUM(2),
    DESYNC(3),
    ACK(4);

    private final int value;

    EventKind(int value) {
        this.value = value;
    }

    public int value() {
        return value;
    }

    public String label() {
        return name().toLowerCase(java.util.Locale.ROOT);
    }

    /** Returns the kind for a wire value, or null when the value is not a known kind. */
    public static EventKind fromValue(int value) {
        for (EventKind kind : values()) {
            if (kind.value == value) {
                return kind;
            }
        }
        return null;
    }
}
