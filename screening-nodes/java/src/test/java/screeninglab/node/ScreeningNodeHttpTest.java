package screeninglab.node;

import static org.junit.jupiter.api.Assertions.*;

import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.Map;
import org.junit.jupiter.api.Test;
import screeninglab.lab.execution.ScreeningOutcomeComparator;
import screeninglab.lab.fixtures.FixtureJson;
import screeninglab.lab.fixtures.PortableFixtureCodec;

final class ScreeningNodeHttpTest {
    private static final Path ROOT = Path.of(".").toAbsolutePath().normalize();
    private static final Path ARTIFACTS = ROOT.resolve("contracts/control-set/examples/handcrafted-v1");
    private static final Path CASES = ROOT.resolve("docs/conformance/handcrafted/cases.jsonl");

    @Test void nodeStartsHealthyWithoutAReachableRepositoryAndRejectsBadTimestampsAsHttp400() throws Exception {
        NodeConfiguration config = new NodeConfiguration("offline-node", "127.0.0.1", 0, URI.create("http://127.0.0.1:1"),
                2, 4, 1_048_576, 16_777_216, 33_554_432, Duration.ofMillis(100), Duration.ofMillis(200));
        ScreeningNodeRuntime runtime = new ScreeningNodeRuntime(new ControlSetPreparer(new ControlSetRepositoryClient(config)));
        try (ScreeningNodeServer node = new ScreeningNodeServer(config, runtime)) {
            node.start(); HttpClient client = HttpClient.newHttpClient(); URI base = URI.create("http://127.0.0.1:" + node.port());
            assertEquals(false, get(client, base.resolve("/v1/node")).get("ready"));
            assertEquals(0, ((java.util.List<?>) get(client, base.resolve("/v1/prepared-control-sets")).get("items")).size());
            var fixtureCase = PortableFixtureCodec.readCase(Files.readAllLines(CASES).getFirst(), 0);
            Map<String, Object> requestJson = castMap(FixtureJson.parse(FixtureJson.write(
                    PortableFixtureCodec.requestValue(fixtureCase.request()))));
            castMap(requestJson.get("context")).put("evaluatedAt", "2025-01-02T03:04:05+00:00");
            Map<?, ?> error = post(client, base.resolve("/v1/screen"), Map.of("controlSet", reference().toJson(),
                    "request", requestJson), 400);
            assertEquals("invalid_request", error.get("code"));
        }
    }

    @Test void lifecycleAndAllHandcraftedCasesWorkOverHttpAndRepositoryCanStop() throws Exception {
        try (ArtifactFixtureServer repo = new ArtifactFixtureServer(ARTIFACTS)) {
            NodeConfiguration defaults = NodeConfiguration.defaults();
            NodeConfiguration config = new NodeConfiguration("test-node", "127.0.0.1", 0, URI.create(repo.uri().value()),
                    4, 16, 1_048_576, 16_777_216, 33_554_432, Duration.ofSeconds(1), Duration.ofSeconds(2));
            ScreeningNodeRuntime runtime = new ScreeningNodeRuntime(new ControlSetPreparer(new ControlSetRepositoryClient(config)));
            try (ScreeningNodeServer node = new ScreeningNodeServer(config, runtime)) {
                node.start();
                HttpClient client = HttpClient.newHttpClient();
                URI base = URI.create("http://127.0.0.1:" + node.port());
                Map<?, ?> descriptor = get(client, base.resolve("/v1/node"));
                assertEquals(false, descriptor.get("ready")); assertEquals("HEALTHY", descriptor.get("health"));
                assertEquals(0, ((Number) descriptor.get("preparedControlSetCount")).intValue());
                assertEquals(0, ((java.util.List<?>) get(client, base.resolve("/v1/prepared-control-sets")).get("items")).size());
                ControlSetReference reference = reference();
                Map<?, ?> prepared = post(client, base.resolve("/v1/prepared-control-sets/prepare"),
                        Map.of("controlSet", reference.toJson()), 200);
                assertEquals(false, prepared.get("alreadyReady"));
                int retrievals = repo.requests();
                ControlSetReference other = new ControlSetReference("another-set", "1", reference.semanticFingerprint(), reference.manifestSha256());
                assertEquals("prepared_control_set_conflict", post(client, base.resolve("/v1/prepared-control-sets/prepare"),
                        Map.of("controlSet", other.toJson()), 409).get("code"));
                ControlSetReference conflict = new ControlSetReference(reference.id(), reference.version(),
                        reference.semanticFingerprint(), "0".repeat(64));
                assertEquals("control_set_reference_conflict", post(client, base.resolve("/v1/prepared-control-sets/prepare"),
                        Map.of("controlSet", conflict.toJson()), 409).get("code"));
                assertEquals("control_set_reference_conflict", post(client, base.resolve("/v1/prepared-control-sets/release"),
                        Map.of("controlSet", conflict.toJson()), 409).get("code"));
                assertEquals(retrievals, repo.requests());
                repo.failing(true);
                Map<?, ?> repeated = post(client, base.resolve("/v1/prepared-control-sets/prepare"),
                        Map.of("controlSet", reference.toJson()), 200);
                assertEquals(true, repeated.get("alreadyReady")); assertEquals(retrievals, repo.requests());
                compareAllCases(client, base, reference);
                concurrentCaseCalls(client, base, reference);
                Map<?, ?> released = post(client, base.resolve("/v1/prepared-control-sets/release"),
                        Map.of("controlSet", reference.toJson()), 200);
                assertEquals(false, released.get("alreadyReleased"));
                assertEquals(true, post(client, base.resolve("/v1/prepared-control-sets/release"),
                        Map.of("controlSet", reference.toJson()), 200).get("alreadyReleased"));
                Map<?, ?> screen = post(client, base.resolve("/v1/screen"), Map.of("controlSet", reference.toJson(),
                        "request", PortableFixtureCodec.requestValue(PortableFixtureCodec.readCase(Files.readAllLines(CASES).getFirst(), 0).request())), 409);
                assertEquals("control_set_not_prepared", screen.get("code"));
                assertEquals(0, ((java.util.List<?>) get(client, base.resolve("/v1/prepared-control-sets")).get("items")).size());
            }
        }
    }

    @Test void failedPreparationPublishesNothingAndRequestLimitIsEnforced() throws Exception {
        try (ArtifactFixtureServer repo = new ArtifactFixtureServer(ARTIFACTS)) {
            NodeConfiguration config = new NodeConfiguration("test-node", "127.0.0.1", 0, URI.create(repo.uri().value()),
                    2, 4, 1024, 16_777_216, 33_554_432, Duration.ofSeconds(1), Duration.ofSeconds(2));
            ScreeningNodeRuntime runtime = new ScreeningNodeRuntime(new ControlSetPreparer(new ControlSetRepositoryClient(config)));
            try (ScreeningNodeServer node = new ScreeningNodeServer(config, runtime)) {
                node.start(); HttpClient client = HttpClient.newHttpClient(); URI base = URI.create("http://127.0.0.1:" + node.port());
                ControlSetReference reference = reference(); repo.replace("manifest.json", "{}".getBytes(StandardCharsets.UTF_8));
                Map<?, ?> failure = post(client, base.resolve("/v1/prepared-control-sets/prepare"), Map.of("controlSet", reference.toJson()), 409);
                assertEquals("invalid_control_set", failure.get("code"));
                assertEquals(0, runtime.selected() == null ? 0 : 1);
                repo.replace("manifest.json", Files.readAllBytes(ARTIFACTS.resolve("manifest.json")));
                repo.replace("datasets.json", "{\"schemaVersion\":\"screeninglab-fixture-datasets-v1\",\"datasets\":[]}".getBytes(StandardCharsets.UTF_8));
                Map<?, ?> payloadFailure = post(client, base.resolve("/v1/prepared-control-sets/prepare"),
                        Map.of("controlSet", reference.toJson()), 409);
                assertEquals("invalid_control_set", payloadFailure.get("code"));
                assertEquals(0, runtime.selected() == null ? 0 : 1);
                HttpRequest oversized = HttpRequest.newBuilder(base.resolve("/v1/prepared-control-sets/release"))
                        .header("Content-Type", "application/json").POST(HttpRequest.BodyPublishers.ofString(" ".repeat(2048))).build();
                assertEquals(413, client.send(oversized, HttpResponse.BodyHandlers.ofString()).statusCode());
            }
        }
    }

    @Test void artifactFileAndAggregateLimitsRejectDuringRetrievalWithoutPublication() throws Exception {
        assertArtifactLimits(1_000, 3_000, 1);
        assertArtifactLimits(2_000, 2_000, 2);
    }

    private static void assertArtifactLimits(int fileLimit, int aggregateLimit, int maximumRequests) throws Exception {
        try (ArtifactFixtureServer repo = new ArtifactFixtureServer(ARTIFACTS)) {
            NodeConfiguration config = new NodeConfiguration("bounded-node", "127.0.0.1", 0, URI.create(repo.uri().value()),
                    2, 4, 1024, fileLimit, aggregateLimit, Duration.ofSeconds(1), Duration.ofSeconds(2));
            ScreeningNodeRuntime runtime = new ScreeningNodeRuntime(new ControlSetPreparer(new ControlSetRepositoryClient(config)));
            try (ScreeningNodeServer node = new ScreeningNodeServer(config, runtime)) {
                node.start(); HttpClient client = HttpClient.newHttpClient(); URI base = URI.create("http://127.0.0.1:" + node.port());
                Map<?, ?> error = post(client, base.resolve("/v1/prepared-control-sets/prepare"),
                        Map.of("controlSet", reference().toJson()), 413);
                assertEquals("artifact_too_large", error.get("code"));
                assertNull(runtime.selected());
                assertTrue(repo.requests() <= maximumRequests);
            }
        }
    }

    private static void compareAllCases(HttpClient client, URI base, ControlSetReference reference) throws Exception {
        long ordinal = 0;
        for (String line : Files.readAllLines(CASES, StandardCharsets.UTF_8)) {
            var fixtureCase = PortableFixtureCodec.readCase(line, ordinal++);
            Map<?, ?> response = post(client, base.resolve("/v1/screen"), Map.of("controlSet", reference.toJson(),
                    "request", PortableFixtureCodec.requestValue(fixtureCase.request())), 200);
            var actual = PortableFixtureCodec.readOutcomeValue(response.get("outcome"));
            assertTrue(ScreeningOutcomeComparator.compare(fixtureCase.expectedOutcome(), actual).equivalent(), "case " + fixtureCase.ordinal());
        }
    }
    private static void concurrentCaseCalls(HttpClient client, URI base, ControlSetReference reference) throws Exception {
        String line = Files.readAllLines(CASES, StandardCharsets.UTF_8).getFirst();
        var fixtureCase = PortableFixtureCodec.readCase(line, 0);
        String body = FixtureJson.write(Map.of("controlSet", reference.toJson(),
                "request", PortableFixtureCodec.requestValue(fixtureCase.request())));
        java.util.concurrent.ExecutorService callers = java.util.concurrent.Executors.newFixedThreadPool(8);
        try {
            var tasks = java.util.stream.IntStream.range(0, 24).<java.util.concurrent.Callable<Boolean>>mapToObj(index -> () -> {
                HttpResponse<String> response = client.send(HttpRequest.newBuilder(base.resolve("/v1/screen"))
                        .header("Content-Type", "application/json").POST(HttpRequest.BodyPublishers.ofString(body)).build(), HttpResponse.BodyHandlers.ofString());
                if (response.statusCode() != 200) return false;
                Map<?, ?> envelope = (Map<?, ?>) FixtureJson.parse(response.body());
                return ScreeningOutcomeComparator.compare(fixtureCase.expectedOutcome(),
                        PortableFixtureCodec.readOutcomeValue(envelope.get("outcome"))).equivalent();
            }).toList();
            for (var result : callers.invokeAll(tasks)) assertTrue(result.get());
        } finally { callers.shutdownNow(); }
    }
    private static ControlSetReference reference() throws Exception {
        Map<?, ?> manifest = (Map<?, ?>) FixtureJson.parse(Files.readString(ARTIFACTS.resolve("manifest.json")));
        Map<?, ?> identity = (Map<?, ?>) manifest.get("identity");
        return new ControlSetReference((String) identity.get("id"), (String) identity.get("version"),
                (String) manifest.get("semanticFingerprint"), PortableFixtureCodec.sha256(ARTIFACTS.resolve("manifest.json")));
    }
    private static Map<?, ?> get(HttpClient client, URI uri) throws Exception {
        HttpResponse<String> response = client.send(HttpRequest.newBuilder(uri).GET().build(), HttpResponse.BodyHandlers.ofString());
        assertEquals(200, response.statusCode()); return (Map<?, ?>) FixtureJson.parse(response.body());
    }
    @SuppressWarnings("unchecked")
    private static Map<String, Object> castMap(Object value) { return (Map<String, Object>) value; }
    private static Map<?, ?> post(HttpClient client, URI uri, Object body, int expectedStatus) throws Exception {
        HttpResponse<String> response = client.send(HttpRequest.newBuilder(uri).header("Content-Type", "application/json")
                .POST(HttpRequest.BodyPublishers.ofString(FixtureJson.write(body))).build(), HttpResponse.BodyHandlers.ofString());
        assertEquals(expectedStatus, response.statusCode(), response.body()); return (Map<?, ?>) FixtureJson.parse(response.body());
    }
}
