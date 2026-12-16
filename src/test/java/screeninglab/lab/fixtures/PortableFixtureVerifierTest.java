package screeninglab.lab.fixtures;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import screeninglab.control.compilation.SnapshotCompiler;
import screeninglab.domain.identity.AttributeProvenance;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.domain.sanctions.ListedEntity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.normalization.NormalizationMode;

class PortableFixtureVerifierTest {
    @TempDir Path temporary;

    @Test
    void independentlyAuthoredBundleVerifiesAcrossAdmissionMatchingAndEvidenceCases() throws Exception {
        FixtureVerificationSummary result = new PortableFixtureVerifier().verify(Path.of("docs/conformance/handcrafted"));
        assertTrue(result.successful());
        assertEquals(10, result.casesVerified());
        assertEquals(10, result.handcraftedCases());
        assertEquals(0, result.referenceGeneratedCases());
        assertEquals(0, result.mismatchCount());
    }

    @Test
    void semanticEvidenceMismatchHasBoundedActionablePathAndValues() throws Exception {
        Path copy = copyHandcrafted();
        Path cases = copy.resolve("cases.jsonl");
        String text = Files.readString(cases, StandardCharsets.UTF_8);
        String changed = text.replaceFirst("\\\"listedName\\\":\\{\\\"value\\\":\\\"ALPHA\\\"",
                "\\\"listedName\\\":{\\\"value\\\":\\\"OMEGA\\\"");
        assertFalse(text.equals(changed));
        Files.writeString(cases, changed, StandardCharsets.UTF_8);
        updateCasesHash(copy);

        FixtureVerificationSummary result = new PortableFixtureVerifier(1).verify(copy);
        assertFalse(result.successful());
        assertEquals(1, result.mismatchCount());
        assertEquals(1, result.mismatchExamples().size());
        assertEquals("$.findings[0].evidence[0].listedName", result.mismatchExamples().getFirst().fieldPath());
        assertTrue(result.mismatchExamples().getFirst().expectedValue().contains("OMEGA"));
        assertTrue(result.mismatchExamples().getFirst().actualValue().contains("ALPHA"));
    }

    @Test
    void detectsFindingOrderEvidenceOrderAndDecisionDifferences() throws Exception {
        Path findingOrder = copyHandcrafted();
        alterCase(findingOrder, 0, row -> {
            @SuppressWarnings("unchecked") var root = (java.util.Map<String, Object>) row;
            @SuppressWarnings("unchecked") var outcome = (java.util.Map<String, Object>) root.get("expectedOutcome");
            @SuppressWarnings("unchecked") var findings = new java.util.ArrayList<>((java.util.List<Object>) outcome.get("findings"));
            outcome.put("findings", findings);
            java.util.Collections.swap(findings, 0, 1);
        });
        FixtureVerificationSummary findingMismatch = new PortableFixtureVerifier(1).verify(findingOrder);
        assertEquals("$.findings[0].sourceIdentity", findingMismatch.mismatchExamples().getFirst().fieldPath());

        Path evidenceOrder = copyHandcrafted();
        alterCase(evidenceOrder, 4, row -> {
            @SuppressWarnings("unchecked") var root = (java.util.Map<String, Object>) row;
            @SuppressWarnings("unchecked") var outcome = (java.util.Map<String, Object>) root.get("expectedOutcome");
            @SuppressWarnings("unchecked") var findings = (java.util.List<Object>) outcome.get("findings");
            @SuppressWarnings("unchecked") var finding = (java.util.Map<String, Object>) findings.get(0);
            @SuppressWarnings("unchecked") var evidence = new java.util.ArrayList<>((java.util.List<Object>) finding.get("evidence"));
            finding.put("evidence", evidence);
            java.util.Collections.swap(evidence, 0, 1);
        });
        FixtureVerificationSummary evidenceMismatch = new PortableFixtureVerifier(1).verify(evidenceOrder);
        assertEquals("$.findings[0].evidence[0].subjectName", evidenceMismatch.mismatchExamples().getFirst().fieldPath());

        Path decision = copyHandcrafted();
        alterCase(decision, 0, row -> {
            @SuppressWarnings("unchecked") var root = (java.util.Map<String, Object>) row;
            @SuppressWarnings("unchecked") var outcome = (java.util.Map<String, Object>) root.get("expectedOutcome");
            outcome.put("decision", "NO_FINDING");
            outcome.put("findings", java.util.List.of());
        });
        FixtureVerificationSummary decisionMismatch = new PortableFixtureVerifier(1).verify(decision);
        assertEquals("$.decision", decisionMismatch.mismatchExamples().getFirst().fieldPath());
    }

    @Test
    void payloadTamperingWithoutUpdatedHashAndUnsupportedSchemaFailExplicitly() throws Exception {
        Path tampered = copyHandcrafted();
        Files.writeString(tampered.resolve("datasets.json"), "{}\n", StandardCharsets.UTF_8);
        IllegalArgumentException integrity = assertThrows(IllegalArgumentException.class,
                () -> new PortableFixtureVerifier().verify(tampered));
        assertTrue(integrity.getMessage().contains("SHA-256"));

        Path unsupported = copyHandcrafted();
        Path manifest = unsupported.resolve("manifest.json");
        Files.writeString(manifest, Files.readString(manifest).replace(PortableFixtureCodec.SCHEMA, "screeninglab-fixture-bundle-v99"),
                StandardCharsets.UTF_8);
        IllegalArgumentException schema = assertThrows(IllegalArgumentException.class,
                () -> new PortableFixtureVerifier().verify(unsupported));
        assertTrue(schema.getMessage().contains("unsupported fixture schema"));
    }

    @Test
    void exportsBoundedRangesDeterministicallyAndRefusesOverwrite() throws Exception {
        var session = new screeninglab.lab.session.LaboratorySession();
        session.generateDataset(); session.compileSnapshot(); session.prepareWorkload(); session.prepareEngine();
        Path one = temporary.resolve("bundle-one");
        Path two = temporary.resolve("bundle-two");
        PortableFixtureExporter exporter = new PortableFixtureExporter();
        exporter.export(one, session.engine(), session.snapshot(), session.workload(), 7, 5);
        exporter.export(two, session.engine(), session.snapshot(), session.workload(), 7, 5);
        for (String file : new String[] { "manifest.json", "datasets.json", "policies.json", "cases.jsonl" })
            assertTrue(java.util.Arrays.equals(Files.readAllBytes(one.resolve(file)), Files.readAllBytes(two.resolve(file))), file);
        FixtureVerificationSummary verified = new PortableFixtureVerifier().verify(one);
        assertEquals(5, verified.casesVerified());
        assertThrows(IllegalArgumentException.class, () -> exporter.export(one, session.engine(), session.snapshot(),
                session.workload(), 0, 1));
    }

    @Test
    void failedExportRemovesTemporarySiblingAndDoesNotPublishDestination() throws Exception {
        var session = new screeninglab.lab.session.LaboratorySession();
        session.generateDataset(); session.compileSnapshot(); session.prepareWorkload(); session.prepareEngine();
        var brokenEngine = new screeninglab.screening.ScreeningEngine() {
            @Override public screeninglab.domain.identity.EngineIdentity identity() { return session.engine().identity(); }
            @Override public screeninglab.domain.snapshot.SnapshotIdentity snapshot() { return session.engine().snapshot(); }
            @Override public screeninglab.domain.outcome.ScreeningOutcome evaluate(screeninglab.domain.input.ScreeningRequest request) {
                throw new IllegalStateException("injected export failure");
            }
        };
        Path destination = temporary.resolve("failed-export");
        assertThrows(IOException.class, () -> new PortableFixtureExporter().export(destination, brokenEngine,
                session.snapshot(), session.workload(), 0, 2));
        assertFalse(Files.exists(destination));
        try (var files = Files.list(temporary)) { assertEquals(0, files.count()); }
    }

    @Test
    void exportRejectsMalformedSurrogateInsteadOfReplacingIt() {
        DatasetIdentity identity = new DatasetIdentity("broken-unicode", "1");
        ListedEntity record = new ListedEntity(new SourceIdentity("authority", "source", "record"),
                java.util.List.of(new IdentityName(new String(new char[] { 'b', 'a', 'd', '-', (char) 0xD800 }),
                        new AttributeProvenance("source", "record", "name"))),
                java.util.List.of());
        SanctionsDataset dataset = new SanctionsDataset(identity, java.util.List.of(record));
        SubjectRole debtor = new SubjectRole("debtor");
        ScreeningProfile policy = new ScreeningProfile(new PolicyReference("broken-policy", "1"), java.util.Set.of(debtor),
                java.util.Set.of(debtor), java.util.List.of(identity), java.util.Set.of(MatchingStrategy.EXACT_NAME), NormalizationMode.IDENTITY);
        var snapshot = new SnapshotCompiler().compile(new SnapshotIdentity("broken", "1"), java.util.List.of(dataset),
                java.util.List.of(policy), "test");
        IllegalArgumentException error = assertThrows(IllegalArgumentException.class, () ->
                new PortableFixtureExporter().export(temporary.resolve("broken"), new screeninglab.screening.reference.ReferenceScreeningEngine(snapshot),
                        snapshot, null, 0, 1));
        assertTrue(error.getMessage().contains("unpaired high surrogate"));
    }

    private Path copyHandcrafted() throws IOException {
        Path source = Path.of("docs/conformance/handcrafted");
        Path copy = temporary.resolve("bundle-copy-" + System.nanoTime());
        Files.createDirectory(copy);
        try (var files = Files.list(source)) {
            for (Path file : files.toList()) Files.copy(file, copy.resolve(file.getFileName()));
        }
        return copy;
    }

    private static void updateCasesHash(Path bundle) throws IOException {
        String hash = PortableFixtureCodec.sha256(bundle.resolve("cases.jsonl"));
        Path manifest = bundle.resolve("manifest.json");
        String old = Files.readString(manifest, StandardCharsets.UTF_8);
        String updated = old.replaceFirst("(\\\"cases.jsonl\\\":\\\")[0-9a-f]{64}(\\\")", "$1" + hash + "$2");
        Files.writeString(manifest, updated, StandardCharsets.UTF_8);
    }

    private static void alterCase(Path bundle, int ordinal, java.util.function.Consumer<Object> mutation) throws Exception {
        Path cases = bundle.resolve("cases.jsonl");
        List<String> rows = Files.readAllLines(cases, StandardCharsets.UTF_8);
        Object parsed = FixtureJson.parse(rows.get(ordinal));
        mutation.accept(parsed);
        rows.set(ordinal, FixtureJson.write(parsed));
        Files.writeString(cases, String.join("\n", rows) + "\n", StandardCharsets.UTF_8);
        updateCasesHash(bundle);
    }
}
