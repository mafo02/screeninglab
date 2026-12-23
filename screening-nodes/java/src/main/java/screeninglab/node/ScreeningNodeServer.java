package screeninglab.node;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.lang.management.ManagementFactory;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ArrayBlockingQueue;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.lab.fixtures.FixtureJson;
import screeninglab.lab.fixtures.PortableFixtureCodec;
import screeninglab.screening.reference.ReferenceScreeningEngine;

/** JDK HTTP adapter with bounded request workers and queue. */
public final class ScreeningNodeServer implements AutoCloseable {
    private final NodeConfiguration configuration;
    private final ScreeningNodeRuntime runtime;
    private final HttpServer server;
    private final ThreadPoolExecutor executor;

    public ScreeningNodeServer(NodeConfiguration configuration, ScreeningNodeRuntime runtime) throws IOException {
        this.configuration = configuration;
        this.runtime = runtime;
        server = HttpServer.create(new InetSocketAddress(configuration.host(), configuration.port()), 64);
        executor = new ThreadPoolExecutor(configuration.workers(), configuration.workers(), 0, TimeUnit.MILLISECONDS,
                new ArrayBlockingQueue<>(configuration.queueCapacity()), r -> {
                    Thread thread = new Thread(r, "screening-node-http"); thread.setDaemon(false); return thread;
                }, new ThreadPoolExecutor.AbortPolicy());
        server.setExecutor(executor);
        server.createContext("/", this::handle);
    }

    public void start() { server.start(); }
    public int port() { return server.getAddress().getPort(); }

    private void handle(HttpExchange exchange) {
        try {
            String path = exchange.getRequestURI().getPath();
            String method = exchange.getRequestMethod();
            Object response;
            if (method.equals("GET") && path.equals("/v1/node")) response = descriptor();
            else if (method.equals("GET") && path.equals("/v1/telemetry")) response = telemetry();
            else if (method.equals("GET") && path.equals("/v1/prepared-control-sets")) response = listPrepared();
            else if (method.equals("POST") && path.equals("/v1/prepared-control-sets/prepare")) response = prepare(readJson(exchange));
            else if (method.equals("POST") && path.equals("/v1/prepared-control-sets/release")) response = release(readJson(exchange));
            else if (method.equals("POST") && path.equals("/v1/screen")) response = screen(readJson(exchange));
            else if (method.equals("POST") && path.equals("/v2/screen")) response = screenV2(readJson(exchange));
            else { send(exchange, 404, Map.of("code", "control_set_not_found", "message", "requested endpoint or Control Set was not found")); return; }
            send(exchange, 200, response);
        } catch (NodeFailure failure) {
            safeSend(exchange, failure.status(), Map.of("code", failure.code(), "message", failure.getMessage()));
        } catch (IllegalArgumentException | IOException failure) {
            safeSend(exchange, 400, Map.of("code", "invalid_wire_representation", "message", "request does not match the canonical wire representation"));
        } catch (RuntimeException failure) {
            System.err.println("node operation failed type=" + failure.getClass().getSimpleName());
            safeSend(exchange, 500, Map.of("code", "internal_service_error", "message", "local node operation failed"));
        } finally { exchange.close(); }
    }

    private Object descriptor() {
        boolean ready = runtime.selected() != null;
        return Map.of("nodeId", configuration.nodeId(),
                "implementation", Map.of("name", ReferenceScreeningEngine.IDENTITY.name(), "version", ReferenceScreeningEngine.IDENTITY.version()),
                "supportedApiVersions", Map.of("screening", List.of("1", "2"), "nodeManagement", List.of("1")),
                "supportedArtifactVersions", List.of("1"),
                "capabilities", Map.of("semantic", List.of(cap("EXACT_NAME"), cap("IDENTITY"), cap("NFC_LOWER_ROOT")), "operational", List.of()),
                "implementationCharacteristics", List.of(Map.of("id", "exhaustive-reference", "version", "1")),
                "health", "HEALTHY", "ready", ready, "preparedControlSetCount", ready ? 1 : 0,
                "limits", Map.of("maxPreparedControlSets", 1, "maxRequestBytes", configuration.maxRequestBytes(),
                        "maxSubjectsPerRequest", NodeConfiguration.MAX_SUBJECTS_PER_REQUEST));
    }
    private static Map<String, Object> cap(String id) { return Map.of("id", id, "version", "1"); }
    private Object listPrepared() {
        PreparedControlSet prepared = runtime.selected();
        return Map.of("items", prepared == null ? List.of() : List.of(Map.of("controlSet", prepared.reference().toJson(), "state", "READY")));
    }
    private Object prepare(Object body) {
        Map<String, Object> obj = object(body); exactKeys(obj, "controlSet");
        ControlSetReference reference = reference(obj.get("controlSet"));
        boolean alreadyReady = runtime.prepare(reference);
        return Map.of("controlSet", reference.toJson(), "state", "READY", "alreadyReady", alreadyReady);
    }
    private Object release(Object body) {
        Map<String, Object> obj = object(body); exactKeys(obj, "controlSet");
        ControlSetReference reference = reference(obj.get("controlSet"));
        boolean alreadyReleased = runtime.release(reference);
        return Map.of("controlSet", reference.toJson(), "state", "RELEASED", "alreadyReleased", alreadyReleased);
    }
    private Object screen(Object body) {
        Map<String, Object> obj = object(body); exactKeys(obj, "controlSet", "request");
        ControlSetReference reference = reference(obj.get("controlSet"));
        ScreeningRequest request;
        try { request = PortableFixtureCodec.readRequestValue(obj.get("request")); }
        catch (RuntimeException failure) { throw new NodeFailure(400, "invalid_wire_representation", "request is not a valid canonical Screening Request"); }
        var outcome = runtime.screen(reference, request);
        return Map.of("controlSet", reference.toJson(), "implementation", Map.of("nodeId", configuration.nodeId(),
                "engine", Map.of("name", ReferenceScreeningEngine.IDENTITY.name(), "version", ReferenceScreeningEngine.IDENTITY.version())),
                "outcome", PortableFixtureCodec.outcomeValue(outcome));
    }

    private Object screenV2(Object body) {
        Map<String, Object> obj = object(body); exactKeys(obj, "controlSet", "request");
        ControlSetReference reference = reference(obj.get("controlSet"));
        ScreeningRequest request;
        try { request = PortableFixtureCodec.readRequestValue(obj.get("request")); }
        catch (RuntimeException failure) { throw new NodeFailure(400, "invalid_wire_representation", "request is not a valid canonical Screening Request"); }
        var outcome = runtime.screen(reference, request);
        String category = null;
        if (outcome.status() == screeninglab.domain.outcome.ExecutionStatus.REJECTED) {
            boolean duplicate = request.subjects().stream().map(subject -> subject.id().value()).distinct().count() != request.subjects().size();
            category = duplicate ? "DUPLICATE_SUBJECT_ID" : "UNKNOWN_POLICY";
        }
        Map<String, Object> result = new java.util.LinkedHashMap<>();
        result.put("controlSet", reference.toJson());
        result.put("implementation", Map.of("nodeId", configuration.nodeId(),
                "engine", Map.of("name", ReferenceScreeningEngine.IDENTITY.name(), "version", ReferenceScreeningEngine.IDENTITY.version())));
        result.put("outcome", PortableFixtureCodec.outcomeValue(outcome));
        if (category != null) result.put("rejectionCategory", category);
        return result;
    }

    private Object telemetry() {
        var memory = ManagementFactory.getMemoryMXBean();
        var threads = ManagementFactory.getThreadMXBean();
        long gcCount = 0, gcMillis = 0;
        for (var collector : ManagementFactory.getGarbageCollectorMXBeans()) {
            if (collector.getCollectionCount() >= 0) gcCount += collector.getCollectionCount();
            if (collector.getCollectionTime() >= 0) gcMillis += collector.getCollectionTime();
        }
        long cpuNanos = -1, physicalMemory = -1;
        var os = ManagementFactory.getOperatingSystemMXBean();
        if (os instanceof com.sun.management.OperatingSystemMXBean extended) {
            cpuNanos = extended.getProcessCpuTime();
            physicalMemory = extended.getTotalMemorySize();
        }
        Runtime runtime = Runtime.getRuntime();
        return Map.of("schemaVersion", "screeninglab-node-telemetry-v1",
                "observedAt", java.time.Instant.now().toString(),
                "processCpuTimeNs", metric(cpuNanos, "nanoseconds", "process-cumulative"),
                "residentMemoryBytes", unavailable("JDK does not expose process RSS through the selected portable management interface"),
                "peakResidentMemoryBytes", unavailable("JDK does not expose process peak RSS through the selected portable management interface"),
                "runtimeHeapUsedBytes", metric(memory.getHeapMemoryUsage().getUsed(), "bytes", "point-in-time"),
                "garbageCollectionCount", metric(gcCount, "collections", "process-cumulative"),
                "garbageCollectionDurationMs", metric(gcMillis, "milliseconds", "process-cumulative"),
                "runtimeThreadCount", metric(threads.getThreadCount(), "threads", "point-in-time"),
                "environment", Map.of("os", System.getProperty("os.name", "unavailable"),
                        "architecture", System.getProperty("os.arch", "unavailable"),
                        "cpuModel", System.getenv().getOrDefault("PROCESSOR_IDENTIFIER", "unavailable"),
                        "logicalCpuCount", runtime.availableProcessors(),
                        "physicalMemoryBytes", physicalMemory < 0 ? Map.of("available", false, "reason", "operating system value unavailable") : metric(physicalMemory, "bytes", "host-constant"),
                        "runtimeVersion", Runtime.version().toString(),
                        "implementation", ReferenceScreeningEngine.IDENTITY.name() + ":" + ReferenceScreeningEngine.IDENTITY.version()));
    }
    private static Map<String, Object> metric(long value, String unit, String scope) { return value < 0 ? unavailable("runtime metric unsupported") : Map.of("available", true, "value", value, "unit", unit, "scope", scope); }
    private static Map<String, Object> unavailable(String reason) { return Map.of("available", false, "reason", reason); }

    private Object readJson(HttpExchange exchange) throws IOException {
        String contentType = exchange.getRequestHeaders().getFirst("Content-Type");
        if (!isJsonMediaType(contentType))
            throw new NodeFailure(415, "unsupported_content_type", "Content-Type must use application/json");
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        byte[] buffer = new byte[8192]; int read;
        while ((read = exchange.getRequestBody().read(buffer)) != -1) {
            if (bytes.size() + read > configuration.maxRequestBytes())
                throw new NodeFailure(413, "request_too_large", "request body exceeds configured byte limit");
            bytes.write(buffer, 0, read);
        }
        try { return FixtureJson.parse(StandardCharsets.UTF_8.newDecoder().decode(java.nio.ByteBuffer.wrap(bytes.toByteArray())).toString()); }
        catch (java.nio.charset.CharacterCodingException failure) { throw new NodeFailure(400, "malformed_request", "request body is not valid UTF-8"); }
        catch (IllegalArgumentException failure) { throw new NodeFailure(400, "malformed_request", "request body is not valid JSON"); }
    }
    private static boolean isJsonMediaType(String value) {
        if (value == null) return false;
        String[] parts = value.split(";", -1);
        if (!parts[0].trim().equalsIgnoreCase("application/json")) return false;
        for (int i = 1; i < parts.length; i++) {
            String parameter = parts[i].trim();
            int equals = parameter.indexOf('=');
            if (equals <= 0 || equals == parameter.length() - 1) return false;
            String name = parameter.substring(0, equals).trim();
            String raw = parameter.substring(equals + 1).trim();
            if (!name.matches("[A-Za-z0-9!#$%&'*+.^_`|~-]+")) return false;
            String parameterValue = raw;
            if (raw.startsWith("\"") && raw.endsWith("\"") && raw.length() >= 2)
                parameterValue = raw.substring(1, raw.length() - 1);
            else if (!raw.matches("[A-Za-z0-9!#$%&'*+.^_`|~-]+")) return false;
            if (name.equalsIgnoreCase("charset") && !parameterValue.equalsIgnoreCase("UTF-8")) return false;
        }
        return true;
    }
    private static ControlSetReference reference(Object value) {
        Map<String, Object> map = object(value); exactKeys(map, "id", "version", "semanticFingerprint", "manifestSha256");
        return new ControlSetReference(string(map.get("id")), string(map.get("version")),
                string(map.get("semanticFingerprint")), string(map.get("manifestSha256")));
    }
    private static Map<String, Object> object(Object value) {
        if (!(value instanceof Map<?, ?> map)) throw new IllegalArgumentException("request must be an object");
        @SuppressWarnings("unchecked") Map<String, Object> cast = (Map<String, Object>) map; return cast;
    }
    private static String string(Object value) { if (!(value instanceof String text)) throw new IllegalArgumentException("required value must be text"); return text; }
    private static void exactKeys(Map<String, Object> map, String... names) {
        if (!map.keySet().equals(java.util.Set.of(names))) throw new IllegalArgumentException("request contains missing or unknown fields");
    }
    private static void send(HttpExchange exchange, int status, Object value) throws IOException {
        byte[] bytes = FixtureJson.write(value).getBytes(StandardCharsets.UTF_8);
        exchange.getResponseHeaders().set("Content-Type", "application/json; charset=utf-8");
        exchange.getResponseHeaders().set("Cache-Control", "no-store");
        exchange.sendResponseHeaders(status, bytes.length);
        exchange.getResponseBody().write(bytes);
    }
    private static void safeSend(HttpExchange exchange, int status, Object value) {
        try { send(exchange, status, value); } catch (IOException ignored) { exchange.close(); }
    }
    @Override public void close() {
        server.stop(1);
        executor.shutdown();
        try { if (!executor.awaitTermination(5, TimeUnit.SECONDS)) executor.shutdownNow(); }
        catch (InterruptedException exception) { executor.shutdownNow(); Thread.currentThread().interrupt(); }
    }
}
