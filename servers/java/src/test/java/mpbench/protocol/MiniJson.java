package mpbench.protocol;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/** A small JSON reader for the test files. It returns Map, List, String, Long, Boolean or null. */
final class MiniJson {
    private final String text;
    private int position;

    private MiniJson(String text) {
        this.text = text;
    }

    static Object parse(String text) {
        MiniJson reader = new MiniJson(text);
        Object value = reader.readValue();
        reader.skipSpace();
        if (reader.position != text.length()) {
            throw new IllegalArgumentException("extra text at " + reader.position);
        }
        return value;
    }

    private Object readValue() {
        skipSpace();
        char next = text.charAt(position);
        if (next == '{') {
            return readObject();
        }
        if (next == '[') {
            return readArray();
        }
        if (next == '"') {
            return readString();
        }
        return readWord();
    }

    private Map<String, Object> readObject() {
        Map<String, Object> result = new LinkedHashMap<>();
        position++;
        skipSpace();
        if (consume('}')) {
            return result;
        }
        do {
            skipSpace();
            String key = readString();
            skipSpace();
            expect(':');
            result.put(key, readValue());
            skipSpace();
        } while (consume(','));
        expect('}');
        return result;
    }

    private List<Object> readArray() {
        List<Object> result = new ArrayList<>();
        position++;
        skipSpace();
        if (consume(']')) {
            return result;
        }
        do {
            result.add(readValue());
            skipSpace();
        } while (consume(','));
        expect(']');
        return result;
    }

    private String readString() {
        expect('"');
        StringBuilder result = new StringBuilder();
        while (text.charAt(position) != '"') {
            char character = text.charAt(position++);
            result.append(character == '\\' ? text.charAt(position++) : character);
        }
        position++;
        return result.toString();
    }

    private Object readWord() {
        int start = position;
        while (position < text.length() && ",]} \n\r\t".indexOf(text.charAt(position)) < 0) {
            position++;
        }
        String word = text.substring(start, position);
        return switch (word) {
            case "true" -> Boolean.TRUE;
            case "false" -> Boolean.FALSE;
            case "null" -> null;
            default -> Long.parseLong(word);
        };
    }

    private void skipSpace() {
        while (position < text.length() && Character.isWhitespace(text.charAt(position))) {
            position++;
        }
    }

    private boolean consume(char expected) {
        if (position < text.length() && text.charAt(position) == expected) {
            position++;
            return true;
        }
        return false;
    }

    private void expect(char expected) {
        if (!consume(expected)) {
            throw new IllegalArgumentException("expected '" + expected + "' at " + position);
        }
    }
}
