package org.github.tess1o.geopulse.ai;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;

import java.io.IOException;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.Queue;
import java.util.concurrent.ConcurrentLinkedQueue;
import java.util.concurrent.CopyOnWriteArrayList;

/**
 * A local OpenAI-compatible server for chat completions. It records every request body and answers with the
 * queued responses in order; once the queue is empty it answers with a plain assistant reply.
 */
public final class FakeOpenAIServer implements AutoCloseable {

    public static final String FINAL_ANSWER = "Final answer from the fake provider";

    private static final String STOP_RESPONSE = """
            {"id":"chatcmpl-1","object":"chat.completion","model":"fake","choices":[{"index":0,
             "message":{"role":"assistant","content":"%s"},"finish_reason":"stop"}]}""".formatted(FINAL_ANSWER);

    public record Reply(int status, String contentType, String body) {
    }

    private final HttpServer server;
    private final List<String> requestBodies = new CopyOnWriteArrayList<>();
    private final Queue<Reply> replies = new ConcurrentLinkedQueue<>();

    public FakeOpenAIServer() throws IOException {
        server = HttpServer.create(new InetSocketAddress(InetAddress.getLoopbackAddress(), 0), 0);
        server.createContext("/", this::handle);
        server.start();
    }

    public String baseUrl() {
        return "http://127.0.0.1:" + server.getAddress().getPort() + "/v1";
    }

    public List<String> requestBodies() {
        return List.copyOf(requestBodies);
    }

    public void enqueue(int status, String body) {
        replies.add(new Reply(status, "application/json", body));
    }

    public void enqueue(int status, String contentType, String body) {
        replies.add(new Reply(status, contentType, body));
    }

    /** A reply asking GeoPulse to call {@code getTodayDate}, which needs no arguments or data. */
    public void enqueueToolCall() {
        enqueue(200, """
                {"id":"chatcmpl-0","object":"chat.completion","model":"fake","choices":[{"index":0,
                 "message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function",
                 "function":{"name":"getTodayDate","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}""");
    }

    public void reset() {
        requestBodies.clear();
        replies.clear();
    }

    private void handle(HttpExchange exchange) throws IOException {
        try (exchange) {
            requestBodies.add(new String(exchange.getRequestBody().readAllBytes(), StandardCharsets.UTF_8));
            Reply reply = replies.poll();
            if (reply == null) {
                reply = new Reply(200, "application/json", STOP_RESPONSE);
            }
            byte[] body = reply.body().getBytes(StandardCharsets.UTF_8);
            exchange.getResponseHeaders().add("Content-Type", reply.contentType());
            exchange.sendResponseHeaders(reply.status(), body.length);
            exchange.getResponseBody().write(body);
        }
    }

    @Override
    public void close() {
        server.stop(0);
    }
}
