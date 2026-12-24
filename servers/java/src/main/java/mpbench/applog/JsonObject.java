package mpbench.applog;

/** Builds one JSON object as text. It is enough for log lines and metrics lines. */
public final class JsonObject {
    private static final int FIRST_PRINTABLE_CHAR = 0x20;

    private final StringBuilder text = new StringBuilder("{");
    private boolean hasFields;

    public JsonObject put(String key, long value) {
        return putRaw(key, Long.toString(value));
    }

    public JsonObject put(String key, String value) {
        return putRaw(key, quote(value));
    }

    /** Writes a number or a boolean as it is, and any other value as a string. */
    public JsonObject put(String key, Object value) {
        if (value instanceof Number || value instanceof Boolean) {
            return putRaw(key, value.toString());
        }
        return putRaw(key, quote(String.valueOf(value)));
    }

    /** Writes text that is already valid JSON. */
    public JsonObject putRaw(String key, String json) {
        if (hasFields) {
            text.append(',');
        }
        hasFields = true;
        text.append(quote(key)).append(':').append(json);
        return this;
    }

    @Override
    public String toString() {
        return text + "}";
    }

    public static String quote(String value) {
        StringBuilder quoted = new StringBuilder(value.length() + 2).append('"');
        for (int index = 0; index < value.length(); index++) {
            appendEscaped(quoted, value.charAt(index));
        }
        return quoted.append('"').toString();
    }

    private static void appendEscaped(StringBuilder out, char character) {
        switch (character) {
            case '"' -> out.append("\\\"");
            case '\\' -> out.append("\\\\");
            case '\n' -> out.append("\\n");
            case '\r' -> out.append("\\r");
            case '\t' -> out.append("\\t");
            default -> {
                if (character < FIRST_PRINTABLE_CHAR) {
                    out.append(String.format("\\u%04x", (int) character));
                } else {
                    out.append(character);
                }
            }
        }
    }
}
