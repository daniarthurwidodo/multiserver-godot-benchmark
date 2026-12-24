package mpbench.protocol;

/** A packet that breaks a rule of SPEC section 1. The instances are shared and have no stack trace. */
public final class PacketException extends Exception {
    public enum Reason {
        TOO_SHORT("too_short", "packet shorter than header"),
        TOO_LARGE("too_large", "packet larger than maximum"),
        VERSION("version", "wrong protocol version"),
        TYPE("type", "unknown message type"),
        FLAGS("flags", "reserved flag bit set"),
        PAYLOAD("payload", "payload does not fit message type");

        private final String code;
        private final String message;
        private final PacketException exception;

        Reason(String code, String message) {
            this.code = code;
            this.message = message;
            this.exception = new PacketException(this);
        }

        /** The error name that protocol/vectors/packets.json uses. */
        public String code() {
            return code;
        }

        public PacketException exception() {
            return exception;
        }
    }

    private final Reason reason;

    private PacketException(Reason reason) {
        super(reason.message, null, false, false);
        this.reason = reason;
    }

    public Reason reason() {
        return reason;
    }
}
