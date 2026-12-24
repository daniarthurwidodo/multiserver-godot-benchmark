package mpbench.session;

import java.util.ArrayList;
import java.util.List;
import mpbench.protocol.Packet;
import mpbench.protocol.PacketCodec;
import mpbench.protocol.PacketException;
import mpbench.transport.Conn;

/** A peer that keeps the packets that the server wrote. A lossy peer behaves like UDP. */
final class TestConn implements Conn {
    private final String name;
    private final boolean isLossy;
    final List<byte[]> written = new ArrayList<>();
    boolean isClosed;

    TestConn(String name, boolean isLossy) {
        this.name = name;
        this.isLossy = isLossy;
    }

    @Override
    public String remote() {
        return name;
    }

    @Override
    public Object key() {
        return name;
    }

    @Override
    public boolean isLossy() {
        return isLossy;
    }

    @Override
    public void send(byte[] data) {
        written.add(data);
    }

    @Override
    public void close() {
        isClosed = true;
    }

    Packet packet(int index) throws PacketException {
        return PacketCodec.decode(written.get(index));
    }

    Packet lastPacket() throws PacketException {
        return packet(written.size() - 1);
    }
}
