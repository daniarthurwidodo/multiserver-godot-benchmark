package mpbench.transport;

import java.net.InetSocketAddress;
import java.net.SocketAddress;

final class RemoteText {
    private RemoteText() {
    }

    static String of(SocketAddress address) {
        if (address instanceof InetSocketAddress inet && inet.getAddress() != null) {
            return inet.getAddress().getHostAddress() + ":" + inet.getPort();
        }
        return String.valueOf(address);
    }
}
