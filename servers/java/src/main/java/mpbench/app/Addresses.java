package mpbench.app;

import java.net.InetSocketAddress;

final class Addresses {
    private static final int MAX_PORT = 65535;

    private Addresses() {
    }

    /** Parses ":9000" (all interfaces) or "127.0.0.1:9000". Throws IllegalArgumentException for a bad address. */
    static InetSocketAddress parse(String text) {
        int colon = text.lastIndexOf(':');
        if (colon < 0) {
            throw new IllegalArgumentException("address \"" + text + "\" has no port");
        }
        int port;
        try {
            port = Integer.parseInt(text.substring(colon + 1));
        } catch (NumberFormatException error) {
            throw new IllegalArgumentException("address \"" + text + "\" has a bad port");
        }
        if (port < 0 || port > MAX_PORT) {
            throw new IllegalArgumentException("address \"" + text + "\" has a port out of range");
        }
        String host = text.substring(0, colon);
        return host.isEmpty() ? new InetSocketAddress(port) : new InetSocketAddress(host, port);
    }
}
