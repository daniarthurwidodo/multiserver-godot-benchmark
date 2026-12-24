package mpbench.transport;

import io.netty.bootstrap.ServerBootstrap;
import io.netty.channel.Channel;
import io.netty.channel.ChannelFuture;
import io.netty.channel.ChannelInitializer;
import io.netty.channel.ChannelOption;
import io.netty.channel.EventLoopGroup;
import io.netty.handler.codec.http.HttpObjectAggregator;
import io.netty.handler.codec.http.HttpServerCodec;
import io.netty.handler.codec.http.websocketx.WebSocketFrameAggregator;
import io.netty.handler.codec.http.websocketx.WebSocketServerProtocolConfig;
import io.netty.handler.codec.http.websocketx.WebSocketServerProtocolHandler;
import io.netty.handler.timeout.ReadTimeoutHandler;
import java.io.IOException;
import java.net.SocketAddress;
import java.util.concurrent.TimeUnit;
import mpbench.protocol.Protocol;

/** The WebSocket server on /ws and the health check on /healthz. One connection is one peer. */
public final class WsServer {
    private static final int ACCEPT_BACKLOG = 1024;
    private static final int MAX_HTTP_REQUEST_BYTES = 8192;
    /** One byte more than the maximum lets the decoder see an oversize packet. A larger frame closes the connection. */
    private static final int MAX_FRAME_BYTES = Protocol.MAX_PACKET_BYTES + 1;
    private static final int IDLE_READ_TIMEOUT_SECONDS = 30;

    /** The event loops of the server: one to accept connections and one to run them. */
    public record Groups(EventLoopGroup boss, EventLoopGroup workers) {
    }

    private final Channel channel;

    private WsServer(Channel channel) {
        this.channel = channel;
    }

    public static WsServer listen(SocketAddress address, Handler handler, Groups groups)
            throws IOException {
        ServerBootstrap bootstrap = new ServerBootstrap()
                .group(groups.boss(), groups.workers())
                .channel(EventLoops.serverChannel())
                .option(ChannelOption.SO_BACKLOG, ACCEPT_BACKLOG)
                .childOption(ChannelOption.TCP_NODELAY, true)
                .childHandler(new ChannelInitializer<Channel>() {
                    @Override
                    protected void initChannel(Channel connection) {
                        addHandlers(connection, handler);
                    }
                });
        ChannelFuture bound = bootstrap.bind(address).awaitUninterruptibly();
        if (!bound.isSuccess()) {
            throw new IOException("listen WebSocket " + address + " failed: " + bound.cause(), bound.cause());
        }
        return new WsServer(bound.channel());
    }

    private static void addHandlers(Channel connection, Handler handler) {
        WebSocketServerProtocolConfig protocol = WebSocketServerProtocolConfig.newBuilder()
                .websocketPath(HttpRouteHandler.PATH_WEBSOCKET)
                .maxFramePayloadLength(MAX_FRAME_BYTES)
                .allowExtensions(false)
                .build();
        connection.pipeline()
                .addLast(new ReadTimeoutHandler(IDLE_READ_TIMEOUT_SECONDS, TimeUnit.SECONDS))
                .addLast(new HttpServerCodec())
                .addLast(new HttpObjectAggregator(MAX_HTTP_REQUEST_BYTES))
                .addLast(new HttpRouteHandler())
                .addLast(new WebSocketServerProtocolHandler(protocol))
                .addLast(new WebSocketFrameAggregator(MAX_FRAME_BYTES))
                .addLast(new WsFrameHandler(handler));
    }

    public SocketAddress localAddress() {
        return channel.localAddress();
    }

    public void close() {
        channel.close().awaitUninterruptibly();
    }
}
