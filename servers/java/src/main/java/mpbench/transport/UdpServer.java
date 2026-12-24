package mpbench.transport;

import io.netty.bootstrap.Bootstrap;
import io.netty.buffer.ByteBuf;
import io.netty.buffer.ByteBufUtil;
import io.netty.channel.Channel;
import io.netty.channel.ChannelFuture;
import io.netty.channel.ChannelHandlerContext;
import io.netty.channel.ChannelInboundHandlerAdapter;
import io.netty.channel.ChannelOption;
import io.netty.channel.EventLoopGroup;
import io.netty.channel.FixedRecvByteBufAllocator;
import io.netty.channel.socket.DatagramPacket;
import io.netty.util.ReferenceCountUtil;
import java.io.IOException;
import java.net.InetSocketAddress;
import java.net.SocketAddress;
import mpbench.applog.Log;
import mpbench.protocol.Protocol;

/** One UDP socket. One datagram is one packet. The remote address identifies the peer. */
public final class UdpServer {
    private static final int SOCKET_BUFFER_BYTES = 4 << 20;
    /** One byte more than the maximum lets the decoder see an oversize packet. */
    private static final int READ_BUFFER_BYTES = Protocol.MAX_PACKET_BYTES + 1;

    private final Channel channel;

    private UdpServer(Channel channel) {
        this.channel = channel;
    }

    public static UdpServer listen(SocketAddress address, Handler handler, EventLoopGroup group)
            throws IOException {
        Bootstrap bootstrap = new Bootstrap()
                .group(group)
                .channel(EventLoops.datagramChannel())
                .option(ChannelOption.SO_RCVBUF, SOCKET_BUFFER_BYTES)
                .option(ChannelOption.SO_SNDBUF, SOCKET_BUFFER_BYTES)
                .option(ChannelOption.RCVBUF_ALLOCATOR, new FixedRecvByteBufAllocator(READ_BUFFER_BYTES))
                .handler(new ReadHandler(handler));
        ChannelFuture bound = bootstrap.bind(address).awaitUninterruptibly();
        if (!bound.isSuccess()) {
            throw new IOException("listen UDP " + address + " failed: " + bound.cause(), bound.cause());
        }
        return new UdpServer(bound.channel());
    }

    public SocketAddress localAddress() {
        return channel.localAddress();
    }

    public void close() {
        channel.close().awaitUninterruptibly();
    }

    private static final class ReadHandler extends ChannelInboundHandlerAdapter {
        private final Handler handler;

        ReadHandler(Handler handler) {
            this.handler = handler;
        }

        @Override
        public void channelRead(ChannelHandlerContext context, Object message) {
            long recvAt = Clock.now();
            try {
                DatagramPacket datagram = (DatagramPacket) message;
                byte[] data = ByteBufUtil.getBytes(datagram.content());
                handler.onPacket(new UdpPeer(context.channel(), datagram.sender(), handler), data, recvAt);
            } finally {
                ReferenceCountUtil.release(message);
            }
        }

        @Override
        public void exceptionCaught(ChannelHandlerContext context, Throwable cause) {
            Log.warn("UDP read failed", "error", cause.toString());
        }
    }

    private static final class UdpPeer implements Conn {
        private final Channel channel;
        private final InetSocketAddress remote;
        private final Handler handler;

        UdpPeer(Channel channel, InetSocketAddress remote, Handler handler) {
            this.channel = channel;
            this.remote = remote;
            this.handler = handler;
        }

        @Override
        public String remote() {
            return RemoteText.of(remote);
        }

        @Override
        public Object key() {
            return remote;
        }

        @Override
        public boolean isLossy() {
            return true;
        }

        @Override
        public void send(byte[] data) {
            ByteBuf content = channel.alloc().directBuffer(data.length).writeBytes(data);
            channel.writeAndFlush(new DatagramPacket(content, remote)).addListener(future -> {
                if (!future.isSuccess()) {
                    handler.onSendFailed(this, future.cause());
                }
            });
        }

        @Override
        public void close() {
            // A UDP peer has no connection to close.
        }
    }
}
