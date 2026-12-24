package mpbench.protocol;

import java.util.Locale;

public enum MessageType {
    JOIN(1),
    WELCOME(2),
    INPUT(3),
    SNAPSHOT(4),
    EVENT(5),
    PING(6),
    RESULT(7);

    private static final MessageType[] BY_VALUE = new MessageType[Protocol.MAX_U8 + 1];

    static {
        for (MessageType type : values()) {
            BY_VALUE[type.value] = type;
        }
    }

    private final int value;

    MessageType(int value) {
        this.value = value;
    }

    public int value() {
        return value;
    }

    public String label() {
        return name().toLowerCase(Locale.ROOT);
    }

    /** Returns the type for a wire value, or null when the value is not a known type. */
    public static MessageType fromValue(int value) {
        if (value < 0 || value >= BY_VALUE.length) {
            return null;
        }
        return BY_VALUE[value];
    }
}
