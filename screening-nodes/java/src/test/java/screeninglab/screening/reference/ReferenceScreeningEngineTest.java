package screeninglab.screening.reference;

import static org.junit.jupiter.api.Assertions.*;

import java.time.Instant;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.Executors;
import java.util.stream.IntStream;
import org.junit.jupiter.api.Test;
import screeninglab.domain.identity.AttributeProvenance;
import screeninglab.domain.identity.EngineIdentity;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.identity.SubjectId;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.identity.SubjectType;
import screeninglab.domain.input.EvaluationContext;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.input.RequestId;
import screeninglab.domain.input.ScreeningPurpose;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.input.ScreeningSubject;
import screeninglab.domain.input.SourceReference;
import screeninglab.domain.outcome.EvaluationAttribution;
import screeninglab.domain.outcome.ExecutionStatus;
import screeninglab.domain.outcome.MatchingEvidence;
import screeninglab.domain.outcome.ScreeningDecision;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.domain.outcome.UnavailableAttribution;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.domain.sanctions.Designation;
import screeninglab.domain.sanctions.ListedEntity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.normalization.NormalizationMode;
import screeninglab.prepared.CompiledPolicy;
import screeninglab.prepared.CompiledSnapshot;
import screeninglab.control.compilation.SnapshotCompiler;

class ReferenceScreeningEngineTest {
    private static final PolicyReference POLICY = new PolicyReference("reference-policy", "4");
    private static final SubjectRole DEBTOR = new SubjectRole("debtor");
    private static final SubjectRole CREDITOR = new SubjectRole("creditor");
    private static final DatasetIdentity DATASET_A = new DatasetIdentity("fixture-a", "1");
    private static final DatasetIdentity DATASET_B = new DatasetIdentity("fixture-b", "1");

    @Test
    void retainsEveryOccurrenceInSubjectDatasetRecordAndNameOrder() {
        IdentityName requestFirst = name("ACME", "request", "req-1", "name-1");
        IdentityName requestSecond = name("acme", "request", "req-1", "name-2");
        ScreeningSubject debtor = subject("debtor-1", DEBTOR, SubjectType.TEXT, requestFirst, requestSecond);
        ScreeningSubject creditor = subject("creditor-1", CREDITOR, SubjectType.UNKNOWN, requestFirst);
        ReferenceScreeningEngine engine = engine(NormalizationMode.NFC_LOWER_ROOT, completeDatasets(), Set.of(DEBTOR),
                Set.of(DEBTOR, CREDITOR));

        ScreeningOutcome outcome = engine.evaluate(request(POLICY, debtor, creditor));

        assertEquals(ExecutionStatus.COMPLETED, outcome.status());
        assertEquals(ScreeningDecision.MATCH, outcome.decision());
        assertEquals(6, outcome.findings().size());
        assertEquals(List.of("debtor-1", "debtor-1", "debtor-1", "creditor-1", "creditor-1", "creditor-1"),
                outcome.findings().stream().map(f -> f.subjectId().value()).toList());
        assertEquals(List.of("record-1", "record-2", "record-3", "record-1", "record-2", "record-3"),
                outcome.findings().stream().map(f -> f.listedEntity().recordId()).toList());
        assertEquals(4, outcome.findings().get(0).evidence().size());
        assertSame(requestFirst, outcome.findings().get(0).evidence().get(0).subjectName());
        assertEquals("primary", outcome.findings().get(0).evidence().get(0).listedName().provenance().attributeReference());
        assertEquals("alias", outcome.findings().get(0).evidence().get(1).listedName().provenance().attributeReference());
        assertSame(requestSecond, outcome.findings().get(0).evidence().get(2).subjectName());
        assertEquals("req-1", outcome.findings().get(0).evidence().get(0).subjectName().provenance().recordReference());
    }

    @Test
    void completesNegativeAndRetainsPositiveFindingsWhenCoverageIsIncomplete() {
        ReferenceScreeningEngine engine = engine(NormalizationMode.IDENTITY, completeDatasets(), Set.of(DEBTOR),
                Set.of(DEBTOR, CREDITOR));
        ScreeningOutcome negative = engine.evaluate(request(POLICY,
                subject("d", DEBTOR, SubjectType.PERSON, name("absent", "request", "r", "n"))));
        assertEquals(ExecutionStatus.COMPLETED, negative.status());
        assertEquals(ScreeningDecision.NO_FINDING, negative.decision());
        assertTrue(negative.findings().isEmpty());

        ScreeningOutcome missingRequired = engine.evaluate(request(POLICY,
                subject("c", CREDITOR, SubjectType.TEXT, name("ACME", "request", "r", "n"))));
        assertEquals(ExecutionStatus.INCOMPLETE, missingRequired.status());
        assertEquals(ScreeningDecision.UNDETERMINED, missingRequired.decision());
        assertFalse(missingRequired.findings().isEmpty());
        assertTrue(missingRequired.attribution() instanceof EvaluationAttribution);

        ScreeningOutcome selectedWithoutNames = engine.evaluate(request(POLICY,
                subject("d", DEBTOR, SubjectType.PERSON, name("ACME", "request", "r", "n")),
                new ScreeningSubject(new SubjectId("c"), SubjectType.TEXT, CREDITOR, List.of())));
        assertEquals(ExecutionStatus.INCOMPLETE, selectedWithoutNames.status());
        assertFalse(selectedWithoutNames.findings().isEmpty());

        ScreeningOutcome noneSelected = engine(NormalizationMode.IDENTITY, completeDatasets(), Set.of(), Set.of(DEBTOR))
                .evaluate(request(POLICY, subject("other", CREDITOR, SubjectType.PERSON, name("ACME", "request", "r", "n"))));
        assertEquals(ExecutionStatus.INCOMPLETE, noneSelected.status());
        assertTrue(noneSelected.findings().isEmpty());

        ScreeningOutcome emptyRequest = engine.evaluate(request(POLICY));
        assertEquals(ExecutionStatus.INCOMPLETE, emptyRequest.status());
        assertTrue(emptyRequest.findings().isEmpty());
    }

    @Test
    void rejectsUnknownPolicyAndAmbiguousSubjectIdentifiersWithoutFindings() {
        ReferenceScreeningEngine engine = engine(NormalizationMode.IDENTITY, completeDatasets(), Set.of(DEBTOR),
                Set.of(DEBTOR, CREDITOR));
        ScreeningOutcome unknown = engine.evaluate(request(new PolicyReference("reference-policy", "5"),
                subject("d", DEBTOR, SubjectType.PERSON, name("ACME", "request", "r", "n"))));
        assertEquals(ExecutionStatus.REJECTED, unknown.status());
        assertEquals(ScreeningDecision.UNDETERMINED, unknown.decision());
        assertTrue(unknown.findings().isEmpty());
        assertInstanceOf(UnavailableAttribution.class, unknown.attribution());
        assertTrue(((UnavailableAttribution) unknown.attribution()).reason().contains("reference-policy:5"));

        ScreeningSubject duplicateA = subject("same", DEBTOR, SubjectType.PERSON, name("ACME", "request", "r", "n"));
        ScreeningSubject duplicateB = subject("same", CREDITOR, SubjectType.TEXT, name("ACME", "request", "r", "n2"));
        ScreeningOutcome duplicate = engine.evaluate(request(POLICY, duplicateA, duplicateB));
        assertEquals(ExecutionStatus.REJECTED, duplicate.status());
        assertTrue(duplicate.findings().isEmpty());
        assertInstanceOf(UnavailableAttribution.class, duplicate.attribution());
    }

    @Test
    void scansOnlyTheDatasetsResolvedByTheExactPolicyVersion() {
        List<SanctionsDataset> datasets = completeDatasets();
        ScreeningProfile selectedOnlyA = new ScreeningProfile(POLICY, Set.of(DEBTOR), Set.of(DEBTOR),
                List.of(DATASET_A), Set.of(MatchingStrategy.EXACT_NAME), NormalizationMode.IDENTITY);
        CompiledSnapshot compiled = new SnapshotCompiler().compile(new SnapshotIdentity("selected", "1"), datasets,
                List.of(selectedOnlyA), "test-runtime");
        ReferenceScreeningEngine engine = new ReferenceScreeningEngine(compiled);
        ScreeningOutcome outcome = engine.evaluate(request(POLICY,
                subject("d", DEBTOR, SubjectType.PERSON, name("Other", "request", "r", "n"))));
        assertEquals(ExecutionStatus.COMPLETED, outcome.status());
        assertEquals(ScreeningDecision.NO_FINDING, outcome.decision());
    }

    @Test
    void comparesOnlyBySelectedModeAndDoesNotFilterBySubjectType() {
        ScreeningRequest uppercase = request(POLICY,
                subject("d", DEBTOR, SubjectType.TEXT, name("ACME", "request", "r", "n")));
        assertEquals(ScreeningDecision.MATCH,
                engine(NormalizationMode.NFC_LOWER_ROOT, datasetWithNames("Acme"), Set.of(DEBTOR), Set.of(DEBTOR))
                        .evaluate(uppercase).decision());
        ScreeningOutcome identity = engine(NormalizationMode.IDENTITY, datasetWithNames("Acme"), Set.of(DEBTOR),
                Set.of(DEBTOR)).evaluate(uppercase);
        assertEquals(ScreeningDecision.NO_FINDING, identity.decision());

        ScreeningOutcome composed = engine(NormalizationMode.NFC_LOWER_ROOT, datasetWithNames("e\u0301"),
                Set.of(DEBTOR), Set.of(DEBTOR)).evaluate(request(POLICY,
                        subject("d", DEBTOR, SubjectType.UNKNOWN, name("é", "request", "r", "n"))));
        assertEquals(ScreeningDecision.MATCH, composed.decision());
        ScreeningOutcome notFolded = engine(NormalizationMode.NFC_LOWER_ROOT, datasetWithNames("Straße"),
                Set.of(DEBTOR), Set.of(DEBTOR)).evaluate(request(POLICY,
                        subject("d", DEBTOR, SubjectType.ORGANISATION, name("STRASSE", "request", "r", "n"))));
        assertEquals(ScreeningDecision.NO_FINDING, notFolded.decision());
    }

    @Test
    void usesRootLocaleAndPreservesWhitespaceAndPunctuation() {
        Locale previous = Locale.getDefault();
        try {
            Locale.setDefault(Locale.forLanguageTag("tr-TR"));
            assertEquals(ScreeningDecision.MATCH, engine(NormalizationMode.NFC_LOWER_ROOT, datasetWithNames("i"),
                    Set.of(DEBTOR), Set.of(DEBTOR)).evaluate(request(POLICY,
                            subject("d", DEBTOR, SubjectType.PERSON, name("I", "request", "r", "n")))).decision());
            assertEquals(ScreeningDecision.NO_FINDING, engine(NormalizationMode.NFC_LOWER_ROOT, datasetWithNames("Acme"),
                    Set.of(DEBTOR), Set.of(DEBTOR)).evaluate(request(POLICY,
                            subject("d", DEBTOR, SubjectType.PERSON, name(" Acme ", "request", "r", "n")))).decision());
            assertEquals(ScreeningDecision.NO_FINDING, engine(NormalizationMode.NFC_LOWER_ROOT, datasetWithNames("Acme"),
                    Set.of(DEBTOR), Set.of(DEBTOR)).evaluate(request(POLICY,
                            subject("d", DEBTOR, SubjectType.PERSON, name("Acme,", "request", "r", "n")))).decision());
        } finally {
            Locale.setDefault(previous);
        }
    }

    @Test
    void failsUnsupportedBoundSemanticsWithCompleteAttributionAndNoPartialFindings() {
        CompiledSnapshot valid = snapshot(NormalizationMode.IDENTITY, completeDatasets(), Set.of(DEBTOR), Set.of(DEBTOR, CREDITOR));
        CompiledPolicy original = valid.policy(POLICY);
        CompiledPolicy unsupported = new CompiledPolicy(original.identity(), original.applicableRoles(), original.requiredRoles(),
                original.datasets(), Set.of(), original.normalizationMode(), original.contentFingerprint());
        CompiledSnapshot malformed = new CompiledSnapshot(valid.manifest(), valid.datasets(), Map.of(POLICY, unsupported),
                valid.preparedNameCount());
        ScreeningOutcome outcome = new ReferenceScreeningEngine(malformed).evaluate(request(POLICY,
                subject("d", DEBTOR, SubjectType.PERSON, name("ACME", "request", "r", "n"))));
        assertEquals(ExecutionStatus.FAILED, outcome.status());
        assertEquals(ScreeningDecision.UNDETERMINED, outcome.decision());
        assertTrue(outcome.findings().isEmpty());
        assertInstanceOf(EvaluationAttribution.class, outcome.attribution());
        EvaluationAttribution attribution = (EvaluationAttribution) outcome.attribution();
        assertEquals(POLICY, attribution.policy());
        assertEquals(ReferenceScreeningEngine.IDENTITY, attribution.engine());
    }

    @Test
    void repeatedEvaluationAndConcurrentCallersHaveEqualSemanticOutcomes() throws Exception {
        ReferenceScreeningEngine engine = engine(NormalizationMode.NFC_LOWER_ROOT, completeDatasets(), Set.of(DEBTOR),
                Set.of(DEBTOR, CREDITOR));
        ScreeningRequest request = request(POLICY, subject("d", DEBTOR, SubjectType.PERSON,
                name("ACME", "request", "r", "n")));
        ScreeningOutcome expected = engine.evaluate(request);
        assertEquals(expected, engine.evaluate(request));
        try (var pool = Executors.newFixedThreadPool(8)) {
            var results = IntStream.range(0, 128).mapToObj(i -> pool.submit(() -> engine.evaluate(request))).toList();
            for (var result : results) assertEquals(expected, result.get());
        }
    }

    @Test
    void blankCanonicalNamesAreRejectedBeforeEngineAdmission() {
        assertThrows(IllegalArgumentException.class,
                () -> name(" \t", "request", "r", "n"));
        assertThrows(IllegalArgumentException.class,
                () -> new screeninglab.prepared.PreparedName(name("x", "source", "r", "n"), " \t"));
    }

    private static ReferenceScreeningEngine engine(NormalizationMode mode, List<SanctionsDataset> datasets,
            Set<SubjectRole> required, Set<SubjectRole> applicable) {
        return new ReferenceScreeningEngine(snapshot(mode, datasets, required, applicable));
    }

    private static CompiledSnapshot snapshot(NormalizationMode mode, List<SanctionsDataset> datasets,
            Set<SubjectRole> required, Set<SubjectRole> applicable) {
        ScreeningProfile profile = new ScreeningProfile(POLICY, applicable, required,
                datasets.stream().map(SanctionsDataset::identity).toList(), Set.of(MatchingStrategy.EXACT_NAME), mode);
        return new SnapshotCompiler().compile(new SnapshotIdentity("test-snapshot", "version-1"), datasets,
                List.of(profile), "test-runtime");
    }

    private static List<SanctionsDataset> completeDatasets() {
        return List.of(
                new SanctionsDataset(DATASET_A, List.of(
                        entity("source-a", "record-1", name("Acme", "list-a", "record-1", "primary"),
                                name("ACME", "list-a", "record-1", "alias")),
                        entity("source-a", "record-2", name("acme", "list-a", "record-2", "primary")))),
                new SanctionsDataset(DATASET_B, List.of(
                        entity("source-b", "record-3", name("ACME", "list-b", "record-3", "primary")))));
    }

    private static List<SanctionsDataset> datasetWithNames(String... names) {
        return List.of(new SanctionsDataset(DATASET_A, List.of(entity("source-a", "record-1",
                java.util.Arrays.stream(names).map(n -> name(n, "list-a", "record-1", "name")).toArray(IdentityName[]::new)))));
    }

    private static ListedEntity entity(String source, String record, IdentityName... names) {
        return new ListedEntity(new SourceIdentity("authority", source, record), List.of(names),
                List.of(new Designation("unused-programme", "unused-value")));
    }

    private static IdentityName name(String value, String source, String record, String attribute) {
        return new IdentityName(value, new AttributeProvenance(source, record, attribute));
    }

    private static ScreeningSubject subject(String id, SubjectRole role, SubjectType type, IdentityName... names) {
        return new ScreeningSubject(new SubjectId(id), type, role, List.of(names));
    }

    private static ScreeningRequest request(PolicyReference policy, ScreeningSubject... subjects) {
        return new ScreeningRequest(new RequestId("request"), new SourceReference("payment-reference"),
                new EvaluationContext(Instant.parse("2026-01-02T03:04:05Z")), ScreeningPurpose.INITIATION,
                policy, List.of(subjects));
    }
}
