package mpbench.transport;

import io.netty.buffer.ByteBuf;
import io.netty.channel.Channel;
import io.netty.handler.codec.http.websocketx.BinaryWebSocketFrame;

/** One WebSocket connection. */
final class WsPeer implements Conn {
    private final Channel channel;
    private final Handler handler;

    WsPeer(Channel channel, Handler handler) {
        this.channel = channel;
        this.handler = handler;
    }

    @Override
    public String remote() {
        return RemoteText.of(channel.remoteAddress());
    }

    @Override
    public Object key() {
        return channel;
    }

    @Override
    public void send(byte[] data) {
        ByteBuf content = channel.alloc().directBuffer(data.length).writeBytes(data);
        channel.writeAndFlush(new BinaryWebSocketFrame(content)).addListener(future -> {
            if (!future.isSuccess()) {
                handler.onSendFailed(this, future.cause());
            }
        });
    }

    @Override
    public void close() {
        channel.close();
    }
}
