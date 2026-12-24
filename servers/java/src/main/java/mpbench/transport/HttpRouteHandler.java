package mpbench.transport;

import io.netty.buffer.Unpooled;
import io.netty.channel.ChannelFutureListener;
import io.netty.channel.ChannelHandlerContext;
import io.netty.channel.ChannelInboundHandlerAdapter;
import io.netty.handler.codec.http.DefaultFullHttpResponse;
import io.netty.handler.codec.http.FullHttpRequest;
import io.netty.handler.codec.http.FullHttpResponse;
import io.netty.handler.codec.http.HttpHeaderNames;
import io.netty.handler.codec.http.HttpResponseStatus;
import io.netty.handler.codec.http.HttpVersion;
import io.netty.handler.codec.http.QueryStringDecoder;
import io.netty.util.ReferenceCountUtil;

/** Answers GET /healthz and passes /ws to the WebSocket handshake. Any other path gets 404. */
final class HttpRouteHandler extends ChannelInboundHandlerAdapter {
    static final String PATH_WEBSOCKET = "/ws";
    static final String PATH_HEALTH = "/healthz";

    @Override
    public void channelRead(ChannelHandlerContext context, Object message) {
        if (!(message instanceof FullHttpRequest request)) {
            context.fireChannelRead(message);
            return;
        }
        String path = new QueryStringDecoder(request.uri()).path();
        if (path.equals(PATH_WEBSOCKET)) {
            context.fireChannelRead(request);
            return;
        }
        HttpResponseStatus status = path.equals(PATH_HEALTH) ? HttpResponseStatus.OK : HttpResponseStatus.NOT_FOUND;
        ReferenceCountUtil.release(request);
        respond(context, status);
    }

    private static void respond(ChannelHandlerContext context, HttpResponseStatus status) {
        FullHttpResponse response = new DefaultFullHttpResponse(HttpVersion.HTTP_1_1, status, Unpooled.EMPTY_BUFFER);
        response.headers().set(HttpHeaderNames.CONTENT_LENGTH, 0);
        response.headers().set(HttpHeaderNames.CONNECTION, "close");
        context.writeAndFlush(response).addListener(ChannelFutureListener.CLOSE);
    }
}
