package screeninglab.node;

import static org.junit.jupiter.api.Assertions.*;

import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.Duration;
import java.util.HexFormat;
import java.util.List;
import java.util.Map;
import java.util.Set;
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
            for (String invalidTimestamp : List.of("2025-01-02T03:04:05+00:00", "2025-02-29T03:04:05Z",
                    "2025-01-02T25:04:05Z", "2025-01-02T03:04:05.1234567890Z")) {
                castMap(requestJson.get("context")).put("evaluatedAt", invalidTimestamp);
                Map<?, ?> error = post(client, base.resolve("/v1/screen"), Map.of("controlSet", reference().toJson(),
                        "request", requestJson), 400);
                assertEquals("invalid_wire_representation", error.get("code"));
            }
            HttpResponse<String> mediaError = postRaw(client, base.resolve("/v1/prepared-control-sets/release"), "{}",
                    "application/jsonp", 415);
            assertEquals("unsupported_content_type", ((Map<?, ?>) FixtureJson.parse(mediaError.body())).get("code"));
            HttpResponse<String> mediaParameter = postRaw(client, base.resolve("/v1/prepared-control-sets/release"),
                    FixtureJson.write(Map.of("controlSet", reference().toJson())), "Application/Json; charset=UTF-8", 200);
            assertEquals("RELEASED", ((Map<?, ?>) FixtureJson.parse(mediaParameter.body())).get("state"));
            postRaw(client, base.resolve("/v1/prepared-control-sets/release"), "{bad", "application/json", 400);
        }
    }

    @Test void lifecycleAndAllHandcraftedCasesWorkOverHttpAndRepositoryCanStop() throws Exception {
        try (ArtifactFixtureServer repo = new ArtifactFixtureServer(ARTIFACTS)) {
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
                assertEquals("control_set_incompatible", post(client, base.resolve("/v1/prepared-control-sets/prepare"),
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
                var unknownPolicy=PortableFixtureCodec.readCase(Files.readAllLines(CASES).get(8),8);
                Map<?,?> structured=post(client,base.resolve("/v2/screen"),Map.of("controlSet",reference.toJson(),"request",PortableFixtureCodec.requestValue(unknownPolicy.request())),200);
                assertEquals("UNKNOWN_POLICY",structured.get("rejectionCategory"));
                var duplicateSubject=PortableFixtureCodec.readCase(Files.readAllLines(CASES).get(9),9);
                Map<?,?> duplicate=post(client,base.resolve("/v2/screen"),Map.of("controlSet",reference.toJson(),"request",PortableFixtureCodec.requestValue(duplicateSubject.request())),200);
                assertEquals("DUPLICATE_SUBJECT_ID",duplicate.get("rejectionCategory"));
                Map<String, Object> bothInvalid = castMap(FixtureJson.parse(FixtureJson.write(
                        PortableFixtureCodec.requestValue(duplicateSubject.request()))));
                bothInvalid.put("policy", Map.of("id", "unknown-policy", "version", "1"));
                Map<?, ?> precedence = post(client, base.resolve("/v2/screen"),
                        Map.of("controlSet", reference.toJson(), "request", bothInvalid), 200);
                assertEquals("UNKNOWN_POLICY", precedence.get("rejectionCategory"));
                Map<?,?> telemetry=get(client,base.resolve("/v1/telemetry"));
                assertEquals("screeninglab-node-telemetry-v1",telemetry.get("schemaVersion"));
                assertFalse(((Map<?,?>)telemetry.get("residentMemoryBytes")).get("available").equals(Boolean.TRUE));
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

    @Test void acquiredPreparedValueCompletesAcrossHttpReleaseAndLaterScreeningIsRejected() throws Exception {
        try (ArtifactFixtureServer repo = new ArtifactFixtureServer(ARTIFACTS)) {
            NodeConfiguration config = new NodeConfiguration("in-flight-node", "127.0.0.1", 0, URI.create(repo.uri().value()),
                    2, 4, 1_048_576, 16_777_216, 33_554_432, Duration.ofSeconds(1), Duration.ofSeconds(2));
            ScreeningNodeRuntime runtime = new ScreeningNodeRuntime(new ControlSetPreparer(new ControlSetRepositoryClient(config)));
            try (ScreeningNodeServer node = new ScreeningNodeServer(config, runtime)) {
                node.start(); HttpClient client = HttpClient.newHttpClient(); URI base = URI.create("http://127.0.0.1:" + node.port());
                ControlSetReference reference = reference();
                post(client, base.resolve("/v1/prepared-control-sets/prepare"), Map.of("controlSet", reference.toJson()), 200);
                var fixtureCase = PortableFixtureCodec.readCase(Files.readAllLines(CASES).getFirst(), 0);
                java.util.concurrent.CountDownLatch acquired = new java.util.concurrent.CountDownLatch(1);
                java.util.concurrent.CountDownLatch continueEvaluation = new java.util.concurrent.CountDownLatch(1);
                java.util.concurrent.ExecutorService evaluator = java.util.concurrent.Executors.newSingleThreadExecutor();
                try {
                    var inFlight = evaluator.submit(() -> {
                        PreparedControlSet prepared = runtime.acquire(reference);
                        assertEquals(reference, prepared.reference());
                        acquired.countDown();
                        if (!continueEvaluation.await(5, java.util.concurrent.TimeUnit.SECONDS))
                            throw new IllegalStateException("test did not release in-flight evaluation gate");
                        return prepared.engine().evaluate(fixtureCase.request());
                    });
                    assertTrue(acquired.await(3, java.util.concurrent.TimeUnit.SECONDS));
                    post(client, base.resolve("/v1/prepared-control-sets/release"), Map.of("controlSet", reference.toJson()), 200);
                    assertNull(runtime.selected());
                    continueEvaluation.countDown();
                    assertTrue(ScreeningOutcomeComparator.compare(fixtureCase.expectedOutcome(), inFlight.get(3, java.util.concurrent.TimeUnit.SECONDS)).equivalent());
                    Map<?, ?> subsequent = post(client, base.resolve("/v1/screen"), Map.of("controlSet", reference.toJson(),
                            "request", PortableFixtureCodec.requestValue(fixtureCase.request())), 409);
                    assertEquals("control_set_not_prepared", subsequent.get("code"));
                } finally {
                    continueEvaluation.countDown();
                    evaluator.shutdownNow();
                }
            }
        }
    }

    @Test void competingIdenticalPrepareRequestsPublishOnce() throws Exception {
        try (ArtifactFixtureServer repo = new ArtifactFixtureServer(ARTIFACTS)) {
            repo.pauseRequests();
            NodeConfiguration config = new NodeConfiguration("competing-node", "127.0.0.1", 0, URI.create(repo.uri().value()),
                    3, 8, 1_048_576, 16_777_216, 33_554_432, Duration.ofSeconds(1), Duration.ofSeconds(3));
            ScreeningNodeRuntime runtime = new ScreeningNodeRuntime(new ControlSetPreparer(new ControlSetRepositoryClient(config)));
            try (ScreeningNodeServer node = new ScreeningNodeServer(config, runtime)) {
                node.start(); URI base = URI.create("http://127.0.0.1:" + node.port());
                HttpClient client = HttpClient.newHttpClient(); ControlSetReference reference = reference();
                java.util.concurrent.ExecutorService callers = java.util.concurrent.Executors.newFixedThreadPool(2);
                java.util.concurrent.CountDownLatch secondSending = new java.util.concurrent.CountDownLatch(1);
                try {
                    var first = callers.submit(() -> post(client, base.resolve("/v1/prepared-control-sets/prepare"),
                            Map.of("controlSet", reference.toJson()), 200));
                    assertTrue(repo.awaitRequest(Duration.ofSeconds(3)));
                    var second = callers.submit(() -> {
                        secondSending.countDown();
                        return post(client, base.resolve("/v1/prepared-control-sets/prepare"), Map.of("controlSet", reference.toJson()), 200);
                    });
                    assertTrue(secondSending.await(3, java.util.concurrent.TimeUnit.SECONDS));
                    repo.resumeRequests();
                    List<Boolean> idempotentResults = List.of(first.get(5, java.util.concurrent.TimeUnit.SECONDS).get("alreadyReady").equals(true),
                            second.get(5, java.util.concurrent.TimeUnit.SECONDS).get("alreadyReady").equals(true));
                    assertTrue(idempotentResults.contains(Boolean.TRUE) && idempotentResults.contains(Boolean.FALSE));
                    assertEquals(3, repo.requests());
                    assertEquals(reference, runtime.selected().reference());
                } finally {
                    repo.resumeRequests(); callers.shutdownNow();
                }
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
                assertEquals("artifact_integrity_mismatch", failure.get("code"));
                assertEquals(0, runtime.selected() == null ? 0 : 1);
                repo.replace("manifest.json", Files.readAllBytes(ARTIFACTS.resolve("manifest.json")));
                repo.replace("datasets.json", "{\"schemaVersion\":\"screeninglab-fixture-datasets-v1\",\"datasets\":[]}".getBytes(StandardCharsets.UTF_8));
                Map<?, ?> payloadFailure = post(client, base.resolve("/v1/prepared-control-sets/prepare"),
                        Map.of("controlSet", reference.toJson()), 409);
                assertEquals("artifact_integrity_mismatch", payloadFailure.get("code"));
                assertEquals(0, runtime.selected() == null ? 0 : 1);
                HttpRequest oversized = HttpRequest.newBuilder(base.resolve("/v1/prepared-control-sets/release"))
                        .header("Content-Type", "application/json").POST(HttpRequest.BodyPublishers.ofString(" ".repeat(2048))).build();
                HttpResponse<String> oversizedResponse = client.send(oversized, HttpResponse.BodyHandlers.ofString());
                assertContractError(oversizedResponse, 413, "request_too_large");
            }
        }
    }

    @Test void artifactFileAndAggregateLimitsRejectDuringRetrievalWithoutPublication() throws Exception {
        assertArtifactLimits(1_000, 3_000, 1);
        assertArtifactLimits(2_000, 2_000, 2);
    }

    @Test void semanticArtifactFailuresAreReachedAfterRefreshingByteHashes() throws Exception {
        assertArtifactFailure(mutateManifest("schemaVersion", "unsupported-manifest-v9"), 409, "control_set_incompatible");
        assertArtifactFailure(mutateDatasetSchema(), 409, "control_set_incompatible");
        assertArtifactFailure(mutateManifestIdentity(), 409, "control_set_incompatible");
        assertArtifactFailure(mutateSemanticFingerprint(), 409, "control_set_incompatible");
        assertArtifactFailure(mutateUnsupportedCapability(), 409, "unsupported_capability");
        assertArtifactFailure(mutateCapabilities(), 409, "control_set_incompatible");
        assertArtifactFailure(mutateCounts(), 409, "control_set_incompatible");
        assertArtifactFailure(mutatePolicyReference(), 409, "control_set_incompatible");
        assertArtifactFailure(mutateManifestInteger(), 409, "control_set_incompatible");
    }

    @Test void missingUnavailableAndTimedOutRepositoriesReturnContractErrors() throws Exception {
        ControlSetReference reference = reference();
        try (ArtifactFixtureServer repo = new ArtifactFixtureServer(ARTIFACTS)) {
            repo.missing("policies.json");
            assertRepositoryError(repo, reference, 404, "control_set_not_found", Duration.ofSeconds(2));
        }
        try (ArtifactFixtureServer repo = new ArtifactFixtureServer(ARTIFACTS)) {
            repo.failing(true);
            assertRepositoryError(repo, reference, 503, "repository_unavailable", Duration.ofSeconds(2));
        }
        try (ArtifactFixtureServer repo = new ArtifactFixtureServer(ARTIFACTS)) {
            repo.pauseRequests();
            try {
                assertRepositoryError(repo, reference, 503, "repository_unavailable", Duration.ofMillis(200));
                assertTrue(repo.awaitRequest(Duration.ofSeconds(1)));
            } finally { repo.resumeRequests(); }
        }
    }

    private static void assertRepositoryError(ArtifactFixtureServer repo, ControlSetReference reference, int status,
            String code, Duration requestTimeout) throws Exception {
        NodeConfiguration config = new NodeConfiguration("repository-test", "127.0.0.1", 0, URI.create(repo.uri().value()),
                2, 4, 1_048_576, 16_777_216, 33_554_432, Duration.ofSeconds(1), requestTimeout);
        ScreeningNodeRuntime runtime = new ScreeningNodeRuntime(new ControlSetPreparer(new ControlSetRepositoryClient(config)));
        try (ScreeningNodeServer node = new ScreeningNodeServer(config, runtime)) {
            node.start(); HttpClient client = HttpClient.newHttpClient(); URI base = URI.create("http://127.0.0.1:" + node.port());
            HttpResponse<String> response = postRaw(client, base.resolve("/v1/prepared-control-sets/prepare"),
                    FixtureJson.write(Map.of("controlSet", reference.toJson())), "application/json", status);
            assertContractError(response, status, code);
            assertNull(runtime.selected());
        }
    }

    private static void assertArtifactFailure(ArtifactSet artifacts, int status, String code) throws Exception {
        try (ArtifactFixtureServer repo = new ArtifactFixtureServer(ARTIFACTS)) {
            artifacts.files().forEach(repo::replace);
            assertRepositoryError(repo, artifacts.reference(), status, code, Duration.ofSeconds(2));
        }
    }

    private static ArtifactSet mutateManifest(String field, Object replacement) throws Exception {
        byte[] datasets = Files.readAllBytes(ARTIFACTS.resolve("datasets.json"));
        byte[] policies = Files.readAllBytes(ARTIFACTS.resolve("policies.json"));
        Map<String, Object> manifest = parseObject(Files.readAllBytes(ARTIFACTS.resolve("manifest.json")));
        manifest.put(field, replacement);
        return artifactSet(manifest, datasets, policies);
    }
    private static ArtifactSet mutateDatasetSchema() throws Exception {
        byte[] datasets = Files.readAllBytes(ARTIFACTS.resolve("datasets.json"));
        byte[] policies = Files.readAllBytes(ARTIFACTS.resolve("policies.json"));
        Map<String, Object> data = parseObject(datasets); data.put("schemaVersion", "screeninglab-fixture-datasets-v9");
        Map<String, Object> manifest = parseObject(Files.readAllBytes(ARTIFACTS.resolve("manifest.json")));
        castMap(castMap(manifest.get("payloads")).get("datasets.json")).put("schemaVersion", "screeninglab-fixture-datasets-v9");
        return artifactSet(manifest, FixtureJson.write(data).getBytes(StandardCharsets.UTF_8), policies);
    }
    private static ArtifactSet mutateManifestIdentity() throws Exception {
        Map<String, Object> manifest = parseObject(Files.readAllBytes(ARTIFACTS.resolve("manifest.json")));
        castMap(manifest.get("identity")).put("id", "wrong-control-set");
        return artifactSet(manifest, Files.readAllBytes(ARTIFACTS.resolve("datasets.json")),
                Files.readAllBytes(ARTIFACTS.resolve("policies.json")));
    }
    private static ArtifactSet mutateSemanticFingerprint() throws Exception {
        Map<String, Object> manifest = parseObject(Files.readAllBytes(ARTIFACTS.resolve("manifest.json")));
        manifest.put("semanticFingerprint", "0".repeat(64));
        return artifactSet(manifest, Files.readAllBytes(ARTIFACTS.resolve("datasets.json")),
                Files.readAllBytes(ARTIFACTS.resolve("policies.json")));
    }
    private static ArtifactSet mutateUnsupportedCapability() throws Exception {
        Map<String, Object> manifest = parseObject(Files.readAllBytes(ARTIFACTS.resolve("manifest.json")));
        castMap(((List<?>) manifest.get("requiredSemanticCapabilities")).getFirst()).put("id", "UNSUPPORTED_MATCHER");
        return artifactSet(manifest, Files.readAllBytes(ARTIFACTS.resolve("datasets.json")),
                Files.readAllBytes(ARTIFACTS.resolve("policies.json")));
    }
    private static ArtifactSet mutateCapabilities() throws Exception {
        Map<String, Object> manifest = parseObject(Files.readAllBytes(ARTIFACTS.resolve("manifest.json")));
        List<Object> capabilities = new java.util.ArrayList<>((List<?>) manifest.get("requiredSemanticCapabilities"));
        capabilities.removeLast();
        manifest.put("requiredSemanticCapabilities", capabilities);
        return artifactSet(manifest, Files.readAllBytes(ARTIFACTS.resolve("datasets.json")),
                Files.readAllBytes(ARTIFACTS.resolve("policies.json")));
    }
    private static ArtifactSet mutateCounts() throws Exception {
        Map<String, Object> manifest = parseObject(Files.readAllBytes(ARTIFACTS.resolve("manifest.json")));
        Map<String, Object> counts = castMap(manifest.get("counts"));
        counts.put("nameOccurrences", ((Long) counts.get("nameOccurrences")) + 1);
        return artifactSet(manifest, Files.readAllBytes(ARTIFACTS.resolve("datasets.json")),
                Files.readAllBytes(ARTIFACTS.resolve("policies.json")));
    }
    private static ArtifactSet mutatePolicyReference() throws Exception {
        byte[] datasets = Files.readAllBytes(ARTIFACTS.resolve("datasets.json"));
        Map<String, Object> policies = parseObject(Files.readAllBytes(ARTIFACTS.resolve("policies.json")));
        Map<String, Object> firstPolicy = castMap(((List<?>) policies.get("policies")).getFirst());
        castMap(((List<?>) firstPolicy.get("datasets")).getFirst()).put("id", "missing-dataset");
        return artifactSet(parseObject(Files.readAllBytes(ARTIFACTS.resolve("manifest.json"))), datasets,
                FixtureJson.write(policies).getBytes(StandardCharsets.UTF_8));
    }
    private static ArtifactSet mutateManifestInteger() throws Exception {
        Map<String, Object> manifest = parseObject(Files.readAllBytes(ARTIFACTS.resolve("manifest.json")));
        castMap(manifest.get("counts")).put("nameOccurrences", new java.math.BigDecimal("4.0"));
        return artifactSet(manifest, Files.readAllBytes(ARTIFACTS.resolve("datasets.json")),
                Files.readAllBytes(ARTIFACTS.resolve("policies.json")));
    }
    private static ArtifactSet artifactSet(Map<String, Object> manifest, byte[] datasets, byte[] policies) throws Exception {
        Map<String, Object> payloads = castMap(manifest.get("payloads"));
        castMap(payloads.get("datasets.json")).put("sha256", sha256(datasets));
        castMap(payloads.get("policies.json")).put("sha256", sha256(policies));
        byte[] manifestBytes = FixtureJson.write(manifest).getBytes(StandardCharsets.UTF_8);
        ControlSetReference reference = new ControlSetReference("handcrafted-snapshot", "1",
                (String) manifest.get("semanticFingerprint"), sha256(manifestBytes));
        return new ArtifactSet(Map.of("manifest.json", manifestBytes, "datasets.json", datasets, "policies.json", policies), reference);
    }
    private static String sha256(byte[] bytes) throws NoSuchAlgorithmException {
        return HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(bytes));
    }
    private static Map<String, Object> parseObject(byte[] bytes) throws Exception {
        return castMap(FixtureJson.parse(StandardCharsets.UTF_8.newDecoder().decode(java.nio.ByteBuffer.wrap(bytes)).toString()));
    }
    private record ArtifactSet(Map<String, byte[]> files, ControlSetReference reference) { }

    private static void assertArtifactLimits(int fileLimit, int aggregateLimit, int maximumRequests) throws Exception {
        try (ArtifactFixtureServer repo = new ArtifactFixtureServer(ARTIFACTS)) {
            NodeConfiguration config = new NodeConfiguration("bounded-node", "127.0.0.1", 0, URI.create(repo.uri().value()),
                    2, 4, 1024, fileLimit, aggregateLimit, Duration.ofSeconds(1), Duration.ofSeconds(2));
            ScreeningNodeRuntime runtime = new ScreeningNodeRuntime(new ControlSetPreparer(new ControlSetRepositoryClient(config)));
            try (ScreeningNodeServer node = new ScreeningNodeServer(config, runtime)) {
                node.start(); HttpClient client = HttpClient.newHttpClient(); URI base = URI.create("http://127.0.0.1:" + node.port());
                Map<?, ?> error = post(client, base.resolve("/v1/prepared-control-sets/prepare"),
                        Map.of("controlSet", reference().toJson()), 413);
                assertEquals("request_too_large", error.get("code"));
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
        HttpResponse<String> response = postRaw(client, uri, FixtureJson.write(body), "application/json", expectedStatus);
        return (Map<?, ?>) FixtureJson.parse(response.body());
    }
    private static HttpResponse<String> postRaw(HttpClient client, URI uri, String body, String contentType, int expectedStatus) throws Exception {
        HttpResponse<String> response = client.send(HttpRequest.newBuilder(uri).header("Content-Type", contentType)
                .POST(HttpRequest.BodyPublishers.ofString(body)).build(), HttpResponse.BodyHandlers.ofString());
        if (expectedStatus >= 400) assertContractError(response, expectedStatus, null);
        else assertEquals(expectedStatus, response.statusCode(), response.body());
        return response;
    }
    private static void assertContractError(HttpResponse<String> response, int status, String expectedCode) throws Exception {
        assertEquals(status, response.statusCode(), response.body());
        Map<?, ?> error = (Map<?, ?>) FixtureJson.parse(response.body());
        assertEquals(Set.of("code", "message"), error.keySet());
        assertTrue(error.get("code") instanceof String code && contractErrorCodes().contains(code), "error code must be in shared schema");
        assertTrue(error.get("message") instanceof String message && !message.isBlank());
        if (expectedCode != null) assertEquals(expectedCode, error.get("code"));
    }
    private static Set<String> contractErrorCodes() throws Exception {
        Map<String, Object> common = castMap(FixtureJson.parse(Files.readString(ROOT.resolve("contracts/screening/schemas/common.schema.json"))));
        Map<String, Object> definitions = castMap(common.get("$defs"));
        Map<String, Object> error = castMap(definitions.get("error"));
        Map<String, Object> properties = castMap(error.get("properties"));
        @SuppressWarnings("unchecked") java.util.List<String> values = (java.util.List<String>) castMap(properties.get("code")).get("enum");
        return Set.copyOf(values);
    }
}
