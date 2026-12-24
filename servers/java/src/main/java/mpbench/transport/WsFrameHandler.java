package mpbench.transport;

import io.netty.buffer.ByteBufUtil;
import io.netty.channel.ChannelHandlerContext;
import io.netty.channel.SimpleChannelInboundHandler;
import io.netty.handler.codec.http.websocketx.BinaryWebSocketFrame;
import io.netty.handler.codec.http.websocketx.WebSocketFrame;
import mpbench.applog.Log;

/** Turns the binary frames of one connection into packets. A text frame is an invalid packet: it counts one error and the connection stays open. */
final class WsFrameHandler extends SimpleChannelInboundHandler<WebSocketFrame> {
    private final Handler handler;
    private WsPeer peer;

    WsFrameHandler(Handler handler) {
        this.handler = handler;
    }

    @Override
    public void handlerAdded(ChannelHandlerContext context) {
        peer = new WsPeer(context.channel(), handler);
    }

    @Override
    protected void channelRead0(ChannelHandlerContext context, WebSocketFrame frame) {
        long recvAt = Clock.now();
        if (frame instanceof BinaryWebSocketFrame) {
            handler.onPacket(peer, ByteBufUtil.getBytes(frame.content()), recvAt);
            return;
        }
        handler.onInvalid(peer);
    }

    @Override
    public void channelInactive(ChannelHandlerContext context) throws Exception {
        handler.onClose(peer);
        super.channelInactive(context);
    }

    @Override
    public void exceptionCaught(ChannelHandlerContext context, Throwable cause) {
        Log.debug("WebSocket connection failed", "remote", peer.remote(), "error", cause.toString());
        context.close();
    }
}
