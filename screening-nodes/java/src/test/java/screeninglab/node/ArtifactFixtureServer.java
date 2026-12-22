package screeninglab.node;

import com.sun.net.httpserver.HttpServer;
import java.io.IOException;
import java.net.InetSocketAddress;
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;

/** Test-only exact-byte implementation of Control Set artifact retrieval. */
final class ArtifactFixtureServer implements AutoCloseable {
    private final HttpServer server;
    private final Path fixture;
    private final Map<String, byte[]> replacements = new ConcurrentHashMap<>();
    private final java.util.Set<String> missing = ConcurrentHashMap.newKeySet();
    private final AtomicInteger requests = new AtomicInteger();
    private volatile boolean failing;
    private volatile java.util.concurrent.CountDownLatch requestGate;
    private volatile java.util.concurrent.CountDownLatch requestArrived;

    ArtifactFixtureServer(Path fixture) throws IOException {
        this.fixture = fixture;
        server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 8);
        server.createContext("/v1/control-sets/artifact", exchange -> {
            requests.incrementAndGet();
            try (exchange) {
                if (failing) { exchange.sendResponseHeaders(503, -1); return; }
                java.util.concurrent.CountDownLatch gate = requestGate;
                if (gate != null) {
                    requestArrived.countDown();
                    try { gate.await(); }
                    catch (InterruptedException exception) { Thread.currentThread().interrupt(); exchange.sendResponseHeaders(503, -1); return; }
                }
                Map<String, String> query = parseQuery(exchange.getRequestURI().getRawQuery());
                if (!"GET".equals(exchange.getRequestMethod()) || !"handcrafted-snapshot".equals(query.get("id"))
                        || !"1".equals(query.get("version"))) { exchange.sendResponseHeaders(404, -1); return; }
                String name = query.get("file");
                if (!java.util.Set.of("manifest.json", "datasets.json", "policies.json").contains(name)) {
                    exchange.sendResponseHeaders(404, -1); return;
                }
                if (missing.contains(name)) { exchange.sendResponseHeaders(404, -1); return; }
                byte[] bytes = replacements.get(name);
                if (bytes == null) bytes = Files.readAllBytes(fixture.resolve(name));
                exchange.getResponseHeaders().set("Content-Type", "application/octet-stream");
                exchange.sendResponseHeaders(200, bytes.length); exchange.getResponseBody().write(bytes);
            }
        });
        server.start();
    }
    URIHolder uri() { return new URIHolder("http://127.0.0.1:" + server.getAddress().getPort()); }
    int requests() { return requests.get(); }
    void failing(boolean value) { failing = value; }
    void replace(String name, byte[] bytes) { replacements.put(name, bytes); }
    void missing(String name) { missing.add(name); }
    void pauseRequests() {
        requestArrived = new java.util.concurrent.CountDownLatch(1);
        requestGate = new java.util.concurrent.CountDownLatch(1);
    }
    boolean awaitRequest(java.time.Duration timeout) throws InterruptedException {
        return requestArrived.await(timeout.toMillis(), java.util.concurrent.TimeUnit.MILLISECONDS);
    }
    void resumeRequests() { if (requestGate != null) requestGate.countDown(); requestGate = null; }
    @Override public void close() { resumeRequests(); server.stop(0); }

    private static Map<String, String> parseQuery(String query) {
        java.util.HashMap<String, String> values = new java.util.HashMap<>();
        if (query == null) return values;
        for (String part : query.split("&")) {
            String[] pair = part.split("=", 2);
            if (pair.length == 2) values.put(URLDecoder.decode(pair[0], StandardCharsets.UTF_8), URLDecoder.decode(pair[1], StandardCharsets.UTF_8));
        }
        return values;
    }
    record URIHolder(String value) { }
}
