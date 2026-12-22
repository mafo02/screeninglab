package screeninglab.node;

import java.net.ServerSocket;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.List;
import java.util.Map;
import screeninglab.lab.execution.ScreeningOutcomeComparator;
import screeninglab.lab.fixtures.FixtureJson;
import screeninglab.lab.fixtures.PortableFixtureCodec;

/** End-to-end smoke client that launches and exercises the packaged executable JAR. */
public final class PackagedNodeSmokeClient {
    private PackagedNodeSmokeClient() { }

    public static void main(String[] args) throws Exception {
        Path root = Path.of(args[0]).toAbsolutePath().normalize();
        Path jar = Path.of(args[1]).toAbsolutePath().normalize();
        Path artifactDirectory = root.resolve("contracts/control-set/examples/handcrafted-v1");
        Path casesPath = root.resolve("docs/conformance/handcrafted/cases.jsonl");
        Process process = null;
        try (ArtifactFixtureServer repository = new ArtifactFixtureServer(artifactDirectory)) {
            int port;
            try (ServerSocket socket = new ServerSocket(0)) { port = socket.getLocalPort(); }
            process = new ProcessBuilder(Path.of(System.getProperty("java.home"), "bin", "java").toString(), "-jar", jar.toString(),
                    "node", "--node-id", "m22-smoke", "--host", "127.0.0.1", "--port", Integer.toString(port),
                    "--repository-url", repository.uri().value(), "--workers", "3", "--queue-capacity", "16")
                    .redirectErrorStream(true).inheritIO().start();
            Process child = process;
            Thread cleanup = new Thread(() -> {
                child.destroy();
                try { if (!child.waitFor(3, java.util.concurrent.TimeUnit.SECONDS)) child.destroyForcibly(); }
                catch (InterruptedException exception) { child.destroyForcibly(); Thread.currentThread().interrupt(); }
            }, "packaged-node-smoke-cleanup");
            Runtime.getRuntime().addShutdownHook(cleanup);
            URI base = URI.create("http://127.0.0.1:" + port);
            HttpClient http = HttpClient.newBuilder().connectTimeout(Duration.ofSeconds(1)).build();
            awaitNode(http, base, process);
            Map<?, ?> descriptor = get(http, base.resolve("/v1/node"));
            require(Boolean.FALSE.equals(descriptor.get("ready")) && "HEALTHY".equals(descriptor.get("health")), "initial descriptor must be healthy and not ready");
            require(list(http, base).isEmpty(), "initial prepared set must be empty");
            ControlSetReference reference = reference(artifactDirectory);
            post(http, base.resolve("/v1/prepared-control-sets/prepare"), Map.of("controlSet", reference.toJson()), 200);
            List<?> prepared = list(http, base);
            require(prepared.size() == 1 && reference.toJson().equals(((Map<?, ?>) ((Map<?, ?>) prepared.getFirst()).get("controlSet"))),
                    "prepared list must show the exact reference");
            List<String> cases = Files.readAllLines(casesPath, StandardCharsets.UTF_8);
            compareCases(http, base, reference, cases, cases.size());
            int retrievalCount = repository.requests();
            require(retrievalCount == 3, "preparation must retrieve exactly three artifacts");
            repository.close();
            compareCases(http, base, reference, cases, Math.min(3, cases.size()));
            Map<?, ?> repeated = post(http, base.resolve("/v1/prepared-control-sets/prepare"), Map.of("controlSet", reference.toJson()), 200);
            require(Boolean.TRUE.equals(repeated.get("alreadyReady")) && repository.requests() == retrievalCount,
                    "offline preparation must be idempotent and perform no retrieval");
            post(http, base.resolve("/v1/prepared-control-sets/release"), Map.of("controlSet", reference.toJson()), 200);
            post(http, base.resolve("/v1/prepared-control-sets/release"), Map.of("controlSet", reference.toJson()), 200);
            var first = PortableFixtureCodec.readCase(cases.getFirst(), 0);
            Map<?, ?> unavailable = post(http, base.resolve("/v1/screen"), Map.of("controlSet", reference.toJson(),
                    "request", PortableFixtureCodec.requestValue(first.request())), 409);
            require("control_set_not_prepared".equals(unavailable.get("code")), "released reference must no longer screen");
            System.out.println("M2.2 packaged HTTP smoke passed: descriptor, prepare, " + cases.size()
                    + " handcrafted cases, offline screening, idempotent prepare and release.");
        } finally {
            if (process != null) {
                process.destroy();
                if (!process.waitFor(5, java.util.concurrent.TimeUnit.SECONDS)) process.destroyForcibly().waitFor();
            }
        }
    }

    private static void awaitNode(HttpClient client, URI base, Process process) throws Exception {
        long deadline = System.nanoTime() + Duration.ofSeconds(15).toNanos();
        while (System.nanoTime() < deadline) {
            if (!process.isAlive()) throw new IllegalStateException("packaged node exited before becoming available: " + process.exitValue());
            try { get(client, base.resolve("/v1/node")); return; }
            catch (Exception unavailable) { Thread.sleep(100); }
        }
        throw new IllegalStateException("packaged node did not become available within 15 seconds");
    }
    private static void compareCases(HttpClient client, URI base, ControlSetReference reference, List<String> cases, int count) throws Exception {
        for (int i = 0; i < count; i++) {
            var fixtureCase = PortableFixtureCodec.readCase(cases.get(i), i);
            Map<?, ?> response = post(client, base.resolve("/v1/screen"), Map.of("controlSet", reference.toJson(),
                    "request", PortableFixtureCodec.requestValue(fixtureCase.request())), 200);
            var outcome = PortableFixtureCodec.readOutcomeValue(response.get("outcome"));
            require(reference.toJson().equals(response.get("controlSet")), "screening response must retain the exact Control Set reference");
            Map<?, ?> implementation = (Map<?, ?>) response.get("implementation");
            require("m22-smoke".equals(implementation.get("nodeId")), "screening response must identify the configured node");
            require(ScreeningOutcomeComparator.compare(fixtureCase.expectedOutcome(), outcome).equivalent(), "handcrafted case " + i + " differs");
        }
    }
    private static ControlSetReference reference(Path artifacts) throws Exception {
        Map<?, ?> manifest = (Map<?, ?>) FixtureJson.parse(Files.readString(artifacts.resolve("manifest.json")));
        Map<?, ?> identity = (Map<?, ?>) manifest.get("identity");
        return new ControlSetReference((String) identity.get("id"), (String) identity.get("version"),
                (String) manifest.get("semanticFingerprint"), PortableFixtureCodec.sha256(artifacts.resolve("manifest.json")));
    }
    private static List<?> list(HttpClient http, URI base) throws Exception { return (List<?>) get(http, base.resolve("/v1/prepared-control-sets")).get("items"); }
    private static Map<?, ?> get(HttpClient http, URI uri) throws Exception {
        HttpResponse<String> response = http.send(HttpRequest.newBuilder(uri).GET().build(), HttpResponse.BodyHandlers.ofString());
        if (response.statusCode() != 200) throw new IllegalStateException("GET " + uri + " returned " + response.statusCode());
        return (Map<?, ?>) FixtureJson.parse(response.body());
    }
    private static Map<?, ?> post(HttpClient http, URI uri, Object body, int expected) throws Exception {
        HttpResponse<String> response = http.send(HttpRequest.newBuilder(uri).header("Content-Type", "application/json")
                .POST(HttpRequest.BodyPublishers.ofString(FixtureJson.write(body))).build(), HttpResponse.BodyHandlers.ofString());
        if (response.statusCode() != expected) throw new IllegalStateException("POST " + uri + " returned " + response.statusCode() + ": " + response.body());
        return (Map<?, ?>) FixtureJson.parse(response.body());
    }
    private static void require(boolean valid, String message) { if (!valid) throw new IllegalStateException(message); }
}
