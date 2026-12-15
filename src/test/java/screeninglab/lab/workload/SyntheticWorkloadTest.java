package screeninglab.lab.workload;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.time.Instant;
import java.util.ArrayList;
import java.util.EnumMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.stream.IntStream;
import org.junit.jupiter.api.Test;
import screeninglab.domain.identity.AttributeProvenance;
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
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.domain.sanctions.Designation;
import screeninglab.domain.sanctions.ListedEntity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.lab.synthetic.GenerationFixtures;
import screeninglab.lab.synthetic.FingerprintWriter;
import screeninglab.lab.synthetic.population.SyntheticIdentityId;
import screeninglab.lab.synthetic.population.PopulationConfiguration;
import screeninglab.lab.synthetic.population.SyntheticPopulation;
import screeninglab.lab.synthetic.sanctions.SyntheticDatasetConfiguration;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsDataset;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsGenerator;

class SyntheticWorkloadTest {
    @Test
    void allScenarioConstructionInvariantsAndTruthAssociationsHold() {
        SyntheticPopulation population = GenerationFixtures.population();
        SyntheticSanctionsDataset dataset = GenerationFixtures.dataset(3);
        SyntheticWorkload workload = GenerationFixtures.workload();
        List<String> listedNames = dataset.canonicalDataset().entities().stream()
                .flatMap(entity -> entity.names().stream()).map(IdentityName::value).toList();
        Map<Scenario, GeneratedRequest> byScenario = new EnumMap<>(Scenario.class);
        List<Scenario> sequence = new ArrayList<>();

        for (int ordinal = 0; ordinal < workload.size(); ordinal++) {
            GeneratedRequest generated = workload.requestAt(ordinal);
            byScenario.put(generated.scenario(), generated);
            sequence.add(generated.scenario());
            assertEquals(workload.configurationFingerprint(), generated.workloadConfigurationFingerprint());
            assertEquals(8, generated.request().subjects().size());
            assertEquals(8, generated.truth().subjects().size());
            assertEquals(generated.request().id(), generated.truth().requestId());
            for (int position = 0; position < 8; position++) {
                var canonicalSubject = generated.request().subjects().get(position);
                var subjectTruth = generated.truth().subjects().get(position);
                assertEquals(canonicalSubject.id(), subjectTruth.subjectId());
                assertEquals(dataset.recordsFor(subjectTruth.syntheticIdentityId()), subjectTruth.sourceIdentities());
                assertFalse(canonicalSubject.id().value().contains(population.configuration().populationId()));
                assertFalse(canonicalSubject.names().getFirst().provenance().recordReference()
                        .contains(population.configuration().populationId()));
                if (position >= 2 && position <= 4) {
                    assertEquals(SubjectType.FINANCIAL_INSTITUTION, canonicalSubject.type());
                    assertTrue(subjectTruth.syntheticIdentityId().ordinal()
                            >= population.configuration().peopleCount());
                }
            }
        }

        assertEquals(Set.of(Scenario.values()), byScenario.keySet());
        assertTrue(IntStream.range(1, sequence.size())
                .filter(index -> sequence.get(index) != sequence.get(index - 1)).count() >= 4);

        GeneratedRequest clean = byScenario.get(Scenario.CLEAN_NEGATIVE);
        assertTrue(clean.truth().subjects().stream().noneMatch(SubjectTruth::listed));
        assertTrue(clean.request().subjects().stream()
                .noneMatch(subject -> listedNames.contains(subject.names().getFirst().value())));

        GeneratedRequest exactPrimary = byScenario.get(Scenario.EXACT_PRIMARY);
        assertTrue(exactPrimary.truth().subjects().getFirst().listed());
        assertEquals(population.identityAt(exactPrimary.truth().subjects().getFirst().syntheticIdentityId().ordinal())
                .primaryName(), exactPrimary.request().subjects().getFirst().names().getFirst().value());

        GeneratedRequest exactAlias = byScenario.get(Scenario.EXACT_ALIAS);
        var aliasTruth = exactAlias.truth().subjects().getFirst();
        var aliasIdentity = population.identityAt(aliasTruth.syntheticIdentityId().ordinal());
        assertTrue(aliasTruth.listed());
        assertNotEquals(aliasIdentity.primaryName(), exactAlias.request().subjects().getFirst()
                .names().getFirst().value());
        assertTrue(listedNames.contains(exactAlias.request().subjects().getFirst().names().getFirst().value()));

        GeneratedRequest caseVariation = byScenario.get(Scenario.CASE_VARIATION);
        var caseTruth = caseVariation.truth().subjects().getFirst();
        String original = population.identityAt(caseTruth.syntheticIdentityId().ordinal()).primaryName();
        String varied = caseVariation.request().subjects().getFirst().names().getFirst().value();
        assertTrue(caseTruth.listed());
        assertNotEquals(original, varied);
        assertEquals(original.toUpperCase(java.util.Locale.ROOT), varied);

        GeneratedRequest collision = byScenario.get(Scenario.IDENTICAL_NAME_COLLISION);
        assertFalse(collision.truth().subjects().getFirst().listed());
        assertTrue(listedNames.contains(collision.request().subjects().getFirst().names().getFirst().value()));
        assertTrue(collision.truth().subjects().stream().noneMatch(SubjectTruth::listed));

        GeneratedRequest crossSource = byScenario.get(Scenario.CROSS_SOURCE_LISTING);
        var crossSourceTruth = crossSource.truth().subjects().getFirst();
        assertEquals(2, crossSourceTruth.sourceIdentities().size());
        assertEquals(2, crossSourceTruth.sourceIdentities().stream().map(SourceIdentity::source).distinct().count());

        GeneratedRequest multiple = byScenario.get(Scenario.MULTIPLE_LISTED_SUBJECTS);
        assertTrue(multiple.truth().subjects().get(0).listed());
        assertTrue(multiple.truth().subjects().get(1).listed());
        assertNotEquals(multiple.truth().subjects().get(0).syntheticIdentityId(),
                multiple.truth().subjects().get(1).syntheticIdentityId());
        assertTrue(multiple.truth().subjects().subList(2, 8).stream().noneMatch(SubjectTruth::listed));

        GeneratedRequest repeated = byScenario.get(Scenario.REPEATED_IDENTITY);
        assertEquals(repeated.truth().subjects().get(0).syntheticIdentityId(),
                repeated.truth().subjects().get(1).syntheticIdentityId());
        assertNotEquals(repeated.truth().subjects().get(0).subjectId(), repeated.truth().subjects().get(1).subjectId());
        assertTrue(repeated.truth().subjects().get(0).listed());
    }

    @Test
    void randomAccessAndConcurrentGenerationAreEquivalentAndFingerprintsAreStable() {
        SyntheticWorkload first = GenerationFixtures.workload();
        SyntheticWorkload second = GenerationFixtures.workload();
        List<GeneratedRequest> sequential = IntStream.range(0, first.size()).mapToObj(first::requestAt).toList();
        List<GeneratedRequest> concurrent = IntStream.range(0, first.size()).parallel().mapToObj(first::requestAt).toList();

        assertEquals(sequential, concurrent);
        assertEquals(first.requestAt(4), first.requestAt(4));
        assertEquals(first.contentFingerprint(), second.contentFingerprint());
        assertNotEquals(first.configurationFingerprint(), first.contentFingerprint());
        assertEquals(Instant.parse("2026-12-15T12:00:00.400Z"), first.requestAt(4).request().context().evaluatedAt());

        SyntheticWorkloadConfiguration changedSeedConfiguration = new SyntheticWorkloadConfiguration(
                "test-workload", 8, 31416, SyntheticWorkload.GENERATOR_VERSION, RequestProfile.COMPLEX,
                new PolicyReference("test-policy", "1"), ScreeningPurpose.INITIATION,
                Instant.parse("2026-12-15T12:00:00Z"), 100,
                GenerationFixtures.workload().configuration().scenarioCounts());
        assertNotEquals(first.contentFingerprint(), GenerationFixtures.workload(changedSeedConfiguration).contentFingerprint());
    }

    @Test
    void supportsZeroOneAndMillionRequestRandomAccessWithoutPredecessorGeneration() {
        SyntheticPopulation population = GenerationFixtures.population();
        SyntheticSanctionsDataset dataset = new SyntheticSanctionsGenerator().generate(
                GenerationFixtures.datasetConfiguration(3), population);
        SyntheticWorkload empty = new SyntheticWorkload(configuration("empty", 0, RequestProfile.MINIMAL,
                Scenario.CLEAN_NEGATIVE, 0), population, dataset);
        assertEquals(0, empty.size());
        assertThrows(IndexOutOfBoundsException.class, () -> empty.requestAt(0));

        SyntheticWorkload one = new SyntheticWorkload(configuration("one", 1, RequestProfile.MINIMAL,
                Scenario.CLEAN_NEGATIVE, 1), population, dataset);
        assertEquals(Scenario.CLEAN_NEGATIVE, one.requestAt(0).scenario());

        SyntheticWorkload million = new SyntheticWorkload(configuration("million", 1_000_000,
                RequestProfile.MINIMAL, Scenario.CLEAN_NEGATIVE, 1_000_000), population, dataset);
        GeneratedRequest last = million.requestAt(999_999);
        assertEquals("million/request/999999", last.request().id().value());
        assertEquals(999_999, last.ordinal());
        assertThrows(IndexOutOfBoundsException.class, () -> million.requestAt(1_000_000));
    }

    @Test
    void rejectsScenarioProfileDatasetAndCompositionInfeasibility() {
        SyntheticPopulation population = GenerationFixtures.population();
        SyntheticSanctionsDataset dataset = new SyntheticSanctionsGenerator().generate(
                GenerationFixtures.datasetConfiguration(3), population);
        assertThrows(IllegalArgumentException.class, () -> new SyntheticWorkloadConfiguration(
                "bad-count", 2, 9, SyntheticWorkload.GENERATOR_VERSION, RequestProfile.MINIMAL,
                new PolicyReference("policy", "1"), ScreeningPurpose.INITIATION,
                Instant.parse("2026-12-15T12:00:00Z"), 1,
                GenerationFixtures.scenarioCounts(Scenario.CLEAN_NEGATIVE, 1)));

        SyntheticWorkloadConfiguration tooFewSubjects = configuration("too-few", 1, RequestProfile.MINIMAL,
                Scenario.MULTIPLE_LISTED_SUBJECTS, 1);
        assertThrows(IllegalArgumentException.class,
                () -> new SyntheticWorkload(tooFewSubjects, population, dataset));

        SyntheticWorkloadConfiguration noAliases = configuration("no-alias", 1, RequestProfile.MINIMAL,
                Scenario.EXACT_ALIAS, 1);
        SyntheticDatasetConfiguration noAliasConfig = new SyntheticDatasetConfiguration(
                new DatasetIdentity("no-alias", "1"), "authority", "a", "b", 2, 1, 0, 0, 1, "v1");
        SyntheticSanctionsDataset noAliasesDataset = new SyntheticSanctionsGenerator().generate(
                noAliasConfig, population);
        assertThrows(IllegalArgumentException.class,
                () -> new SyntheticWorkload(noAliases, population, noAliasesDataset));

        SyntheticWorkloadConfiguration noOverlap = configuration("no-overlap", 1, RequestProfile.MINIMAL,
                Scenario.CROSS_SOURCE_LISTING, 1);
        SyntheticDatasetConfiguration noOverlapConfig = new SyntheticDatasetConfiguration(
                new DatasetIdentity("no-overlap", "1"), "authority", "a", "b", 2, 2, 0, 0, 1, "v1");
        SyntheticSanctionsDataset noOverlapDataset = new SyntheticSanctionsGenerator().generate(
                noOverlapConfig, population);
        assertThrows(IllegalArgumentException.class,
                () -> new SyntheticWorkload(noOverlap, population, noOverlapDataset));

        SyntheticWorkloadConfiguration tooManySubjects = configuration("fillers", 1, RequestProfile.STRESS,
                Scenario.CLEAN_NEGATIVE, 1);
        SyntheticDatasetConfiguration manyListedConfig = new SyntheticDatasetConfiguration(
                new DatasetIdentity("many-listed", "1"), "authority", "a", "b", 20, 20, 0, 5, 1, "v1");
        SyntheticSanctionsDataset manyListedDataset = new SyntheticSanctionsGenerator().generate(
                manyListedConfig, population);
        assertThrows(IllegalArgumentException.class,
                () -> new SyntheticWorkload(tooManySubjects, population, manyListedDataset));

        SyntheticPopulation peopleOnly = new SyntheticPopulation(new PopulationConfiguration(
                "people-only", 60, 0, 2, 42, SyntheticPopulation.GENERATOR_VERSION),
                screeninglab.lab.synthetic.population.NameVocabulary.loadBundled());
        SyntheticDatasetConfiguration peopleOnlyConfig = new SyntheticDatasetConfiguration(
                new DatasetIdentity("people-only", "1"), "authority", "a", "b", 2, 1, 0, 0, 1, "v1");
        SyntheticSanctionsDataset peopleOnlyDataset = new SyntheticSanctionsGenerator().generate(
                peopleOnlyConfig, peopleOnly);
        SyntheticWorkloadConfiguration typicalNegative = configuration("people-only-workload", 1,
                RequestProfile.TYPICAL, Scenario.CLEAN_NEGATIVE, 1);
        assertThrows(IllegalArgumentException.class,
                () -> new SyntheticWorkload(typicalNegative, peopleOnly, peopleOnlyDataset));

        SyntheticWorkloadConfiguration timeOverflow = new SyntheticWorkloadConfiguration("time-overflow", 2,
                1, SyntheticWorkload.GENERATOR_VERSION, RequestProfile.MINIMAL,
                new PolicyReference("policy", "1"), ScreeningPurpose.INITIATION,
                Instant.MAX, 1, GenerationFixtures.scenarioCounts(Scenario.CLEAN_NEGATIVE, 2));
        assertThrows(IllegalArgumentException.class,
                () -> new SyntheticWorkload(timeOverflow, population, dataset));

        EnumMap<Scenario, Integer> overflowingScenarioCounts = new EnumMap<>(Scenario.class);
        overflowingScenarioCounts.put(Scenario.CLEAN_NEGATIVE, Integer.MAX_VALUE);
        overflowingScenarioCounts.put(Scenario.EXACT_PRIMARY, 1);
        assertThrows(ArithmeticException.class, () -> new SyntheticWorkloadConfiguration(
                "scenario-overflow", Integer.MAX_VALUE, 1, SyntheticWorkload.GENERATOR_VERSION,
                RequestProfile.MINIMAL, new PolicyReference("policy", "1"), ScreeningPurpose.INITIATION,
                Instant.EPOCH, 0, overflowingScenarioCounts));
    }

    @Test
    void scenarioCompositionCountsRemainExactUnderSeededInterleaving() {
        SyntheticPopulation population = GenerationFixtures.population();
        String identityBeforeWorkloadGeneration = population.identityAt(17).primaryName();
        SyntheticSanctionsDataset dataset = new SyntheticSanctionsGenerator().generate(
                GenerationFixtures.datasetConfiguration(3), population);
        EnumMap<Scenario, Integer> counts = new EnumMap<>(Scenario.class);
        counts.put(Scenario.CLEAN_NEGATIVE, 5);
        counts.put(Scenario.EXACT_PRIMARY, 3);
        counts.put(Scenario.CASE_VARIATION, 2);
        SyntheticWorkload workload = new SyntheticWorkload(new SyntheticWorkloadConfiguration(
                "composed", 10, 9, SyntheticWorkload.GENERATOR_VERSION, RequestProfile.TYPICAL,
                new PolicyReference("policy", "1"), ScreeningPurpose.EXECUTION,
                Instant.parse("2026-12-15T12:00:00Z"), 0, counts), population, dataset);
        EnumMap<Scenario, Integer> actual = new EnumMap<>(Scenario.class);
        List<Scenario> order = new ArrayList<>();
        for (int ordinal = 0; ordinal < workload.size(); ordinal++) {
            Scenario scenario = workload.requestAt(ordinal).scenario();
            order.add(scenario);
            actual.merge(scenario, 1, Integer::sum);
        }
        assertEquals(counts, actual);
        EnumMap<Scenario, Integer> alternateComposition = new EnumMap<>(Scenario.class);
        alternateComposition.put(Scenario.CLEAN_NEGATIVE, 10);
        SyntheticWorkload alternate = new SyntheticWorkload(new SyntheticWorkloadConfiguration(
                "alternate-composition", 10, 112, SyntheticWorkload.GENERATOR_VERSION,
                RequestProfile.TYPICAL, new PolicyReference("policy", "1"), ScreeningPurpose.EXECUTION,
                Instant.parse("2026-12-15T12:00:00Z"), 0, alternateComposition), population, dataset);
        assertEquals(Scenario.CLEAN_NEGATIVE, alternate.requestAt(0).scenario());
        assertEquals(identityBeforeWorkloadGeneration, population.identityAt(17).primaryName());
        assertTrue(IntStream.range(1, order.size())
                .filter(index -> order.get(index) != order.get(index - 1)).count() >= 5);
    }

    @Test
    void workloadRejectsDatasetGeneratedFromDifferentPopulationConfiguration() {
        SyntheticPopulation original = GenerationFixtures.population();
        SyntheticSanctionsDataset dataset = new SyntheticSanctionsGenerator().generate(
                GenerationFixtures.datasetConfiguration(3), original);
        SyntheticPopulation differentSeed = GenerationFixtures.population(2, 43);
        SyntheticWorkloadConfiguration configuration = configuration("mismatched", 1,
                RequestProfile.MINIMAL, Scenario.EXACT_PRIMARY, 1);

        assertThrows(IllegalArgumentException.class,
                () -> new SyntheticWorkload(configuration, differentSeed, dataset));
    }

    @Test
    void verifiesGroundTruthAgainstAnIndependentlyConstructedCanonicalFixture() {
        DatasetIdentity datasetIdentity = new DatasetIdentity("fixture-dataset", "v4");
        SourceIdentity sourceIdentity = new SourceIdentity("fixture-authority", "fixture-source", "rec-7");
        IdentityName listedName = new IdentityName("Fixture Listed", new AttributeProvenance(
                "fixture-source", "rec-7", "primary"));
        SanctionsDataset dataset = new SanctionsDataset(datasetIdentity, List.of(new ListedEntity(
                sourceIdentity, List.of(listedName), List.of(new Designation("fixture-program", "listed")))));
        RequestId requestId = new RequestId("fixture-request");
        SubjectId subjectId = new SubjectId("fixture-subject");
        ScreeningRequest request = new ScreeningRequest(requestId, new SourceReference("fixture-activity"),
                new EvaluationContext(Instant.parse("2026-01-01T00:00:00Z")), ScreeningPurpose.EXECUTION,
                new PolicyReference("fixture-policy", "1"), List.of(new ScreeningSubject(subjectId,
                        SubjectType.PERSON, new SubjectRole("debtor"), List.of(new IdentityName(
                                "Fixture Listed", new AttributeProvenance("fixture-workload", "fixture-request", "subject-0"))))));
        RequestTruth truth = new RequestTruth(requestId, datasetIdentity,
                SyntheticSanctionsGenerator.contentFingerprint(dataset), List.of(new SubjectTruth(subjectId,
                        new SyntheticIdentityId("private-fixture-population", 17), List.of(sourceIdentity))));

        assertEquals(request.id(), truth.requestId());
        assertTrue(truth.subjects().getFirst().listed());
        assertEquals("Fixture Listed", dataset.entities().getFirst().names().getFirst().value());
        assertEquals(truth.subjects().getFirst().sourceIdentities().getFirst(),
                dataset.entities().getFirst().identity());
        assertFalse(request.subjects().getFirst().id().value().contains("private-fixture-population"));
        assertFalse(request.subjects().getFirst().names().getFirst().provenance().recordReference()
                .contains("private-fixture-population"));

        RequestTruth unlistedTruth = new RequestTruth(requestId, datasetIdentity,
                truth.datasetContentFingerprint(), List.of(new SubjectTruth(subjectId,
                        new SyntheticIdentityId("private-fixture-population", 18), List.of())));
        assertFalse(unlistedTruth.subjects().getFirst().listed());
    }

    @Test
    void workloadAndTruthConfigurationsDefensivelyCopyMutableInputs() {
        EnumMap<Scenario, Integer> mutableCounts = new EnumMap<>(Scenario.class);
        mutableCounts.put(Scenario.CLEAN_NEGATIVE, 1);
        SyntheticWorkloadConfiguration configuration = new SyntheticWorkloadConfiguration("copy", 1, 2,
                SyntheticWorkload.GENERATOR_VERSION, RequestProfile.MINIMAL,
                new PolicyReference("policy", "1"), ScreeningPurpose.INITIATION,
                Instant.EPOCH, 0, mutableCounts);
        mutableCounts.put(Scenario.CLEAN_NEGATIVE, 0);
        assertEquals(1, configuration.scenarioCounts().get(Scenario.CLEAN_NEGATIVE));
        assertThrows(UnsupportedOperationException.class,
                () -> configuration.scenarioCounts().put(Scenario.EXACT_PRIMARY, 1));

        SyntheticIdentityId identityId = new SyntheticIdentityId("private", 1);
        SourceIdentity sourceIdentity = new SourceIdentity("authority", "source", "record");
        ArrayList<SourceIdentity> mutableSources = new ArrayList<>(List.of(sourceIdentity));
        SubjectTruth subjectTruth = new SubjectTruth(new SubjectId("subject"), identityId, mutableSources);
        mutableSources.clear();
        assertEquals(List.of(sourceIdentity), subjectTruth.sourceIdentities());

        ArrayList<SubjectTruth> mutableSubjects = new ArrayList<>(List.of(subjectTruth));
        RequestTruth requestTruth = new RequestTruth(new RequestId("request"), new DatasetIdentity("dataset", "1"),
                "0".repeat(64), mutableSubjects);
        mutableSubjects.clear();
        assertEquals(List.of(subjectTruth), requestTruth.subjects());
    }

    private static SyntheticWorkloadConfiguration configuration(
            String id, int requestCount, RequestProfile profile, Scenario scenario, int scenarioCount) {
        Map<Scenario, Integer> counts = GenerationFixtures.scenarioCounts(scenario, scenarioCount);
        return new SyntheticWorkloadConfiguration(id, requestCount, 9,
                SyntheticWorkload.GENERATOR_VERSION, profile, new PolicyReference("policy", "1"),
                ScreeningPurpose.INITIATION, Instant.parse("2026-12-15T12:00:00Z"), 1, counts);
    }
}
