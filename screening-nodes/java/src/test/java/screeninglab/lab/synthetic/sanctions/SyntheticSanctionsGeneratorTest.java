package screeninglab.lab.synthetic.sanctions;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.HashSet;
import java.util.List;
import java.util.Set;
import org.junit.jupiter.api.Test;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.lab.synthetic.GenerationFixtures;
import screeninglab.lab.synthetic.population.SyntheticIdentityId;
import screeninglab.lab.synthetic.population.SyntheticPopulation;

class SyntheticSanctionsGeneratorTest {
    private final SyntheticSanctionsGenerator generator = new SyntheticSanctionsGenerator();

    @Test
    void createsExactSourceCountsAliasesAndZeroPartialAndFullOverlap() {
        for (int overlap : List.of(0, 3, 7)) {
            SyntheticSanctionsDataset generated = generator.generate(
                    GenerationFixtures.datasetConfiguration(overlap), GenerationFixtures.population());
            assertEquals(8, generated.canonicalDataset().entities().stream()
                    .filter(entity -> entity.identity().source().equals("source-a")).count());
            assertEquals(7, generated.canonicalDataset().entities().stream()
                    .filter(entity -> entity.identity().source().equals("source-b")).count());
            assertEquals(15 - overlap, generated.distinctIdentityCount());
            assertEquals(overlap, generated.crossSourceIdentityIds().size());
            assertEquals(15, generated.sourceRecordCount());
            assertEquals(45, generated.searchableNameEntryCount());
            assertTrue(generated.canonicalDataset().entities().stream()
                    .allMatch(entity -> entity.names().size() == 3));
        }
    }

    @Test
    void keepsIndependentSourceRecordsAndLabMembershipOutsideCanonicalProvenance() {
        SyntheticSanctionsDataset generated = GenerationFixtures.dataset(3);
        for (SyntheticIdentityId id : generated.crossSourceIdentityIds()) {
            var records = generated.recordsFor(id);
            assertEquals(2, records.size());
            assertNotEquals(records.get(0), records.get(1));
            var first = generated.entity(records.get(0));
            var second = generated.entity(records.get(1));
            assertEquals(first.names().getFirst().value(), second.names().getFirst().value());
            assertEquals(first.identity().recordId(), first.names().getFirst().provenance().recordReference());
            assertEquals(second.identity().recordId(), second.names().getFirst().provenance().recordReference());
            assertTrue(first.names().stream().noneMatch(name ->
                    name.provenance().recordReference().contains(generated.populationId())));
        }
        assertThrows(UnsupportedOperationException.class,
                () -> generated.membership().clear());
        assertThrows(UnsupportedOperationException.class,
                () -> generated.recordsFor(generated.listedIdentityAt(0)).clear());
    }

    @Test
    void configurationAndContentFingerprintsAreSeparateDeterministicAndSensitive() {
        SyntheticPopulation population = GenerationFixtures.population();
        SyntheticDatasetConfiguration original = GenerationFixtures.datasetConfiguration(3);
        SyntheticSanctionsDataset first = generator.generate(original, population);
        SyntheticSanctionsDataset repeat = generator.generate(original, population);
        SyntheticDatasetConfiguration newLogicalVersion = new SyntheticDatasetConfiguration(
                new DatasetIdentity("renamed-dataset", "2"), original.authority(), original.sourceA(),
                original.sourceB(), original.sourceARecordCount(), original.sourceBRecordCount(),
                original.aliasesPerRecord(), original.overlapCount(), original.seed(), original.generatorVersion());
        SyntheticSanctionsDataset renamed = generator.generate(newLogicalVersion, population);
        SyntheticDatasetConfiguration changedSeed = new SyntheticDatasetConfiguration(
                original.identity(), original.authority(), original.sourceA(), original.sourceB(),
                original.sourceARecordCount(), original.sourceBRecordCount(), original.aliasesPerRecord(),
                original.overlapCount(), original.seed() + 1, original.generatorVersion());
        SyntheticSanctionsDataset changed = generator.generate(changedSeed, population);

        assertEquals(first.configurationFingerprint(), repeat.configurationFingerprint());
        assertEquals(first.contentFingerprint(), repeat.contentFingerprint());
        assertNotEquals(first.configurationFingerprint(), renamed.configurationFingerprint());
        assertEquals(first.contentFingerprint(), renamed.contentFingerprint());
        assertNotEquals(first.contentFingerprint(), changed.contentFingerprint());
        assertTrue(first.contentFingerprint().matches("[0-9a-f]{64}"));
    }

    @Test
    void complementRanksCoverOnlyUnlistedIdentitiesAndLargeOrdinalsAreDirect() {
        SyntheticSanctionsDataset generated = GenerationFixtures.dataset(3);
        SyntheticPopulation population = GenerationFixtures.population();
        Set<SyntheticIdentityId> selected = new HashSet<>();
        long complementCount = generated.populationSize() - generated.distinctIdentityCount();
        for (long rank = 0; rank < complementCount; rank++) {
            SyntheticIdentityId identity = generated.unlistedIdentityAt(rank);
            assertTrue(generated.recordsFor(identity).isEmpty());
            assertTrue(selected.add(identity));
        }
        assertEquals(complementCount, selected.size());
        assertThrows(IndexOutOfBoundsException.class, () -> generated.unlistedIdentityAt(complementCount));

        Set<SyntheticIdentityId> unlistedOrganisations = new HashSet<>();
        for (long rank = 0; rank < generated.unlistedOrganisationCount(); rank++) {
            SyntheticIdentityId identity = generated.unlistedOrganisationAt(rank);
            assertTrue(identity.ordinal() >= population.configuration().peopleCount());
            assertTrue(generated.recordsFor(identity).isEmpty());
            assertTrue(unlistedOrganisations.add(identity));
        }
        assertEquals(generated.unlistedOrganisationCount(), unlistedOrganisations.size());
        assertThrows(IndexOutOfBoundsException.class,
                () -> generated.unlistedOrganisationAt(generated.unlistedOrganisationCount()));
    }

    @Test
    void rejectsImpossibleOverlapPopulationAndAliasConfigurations() {
        assertThrows(IllegalArgumentException.class, () -> new SyntheticDatasetConfiguration(
                new DatasetIdentity("bad", "1"), "authority", "a", "b", 1, 2, 0, 2, 1, "v1"));

        SyntheticDatasetConfiguration tooLarge = new SyntheticDatasetConfiguration(
                new DatasetIdentity("large", "1"), "authority", "a", "b", 40, 30, 0, 0, 1, "v1");
        assertThrows(IllegalArgumentException.class,
                () -> generator.generate(tooLarge, GenerationFixtures.population()));

        SyntheticDatasetConfiguration tooManyAliases = new SyntheticDatasetConfiguration(
                new DatasetIdentity("alias", "1"), "authority", "a", "b", 1, 0, 3, 0, 1, "v1");
        assertThrows(IllegalArgumentException.class,
                () -> generator.generate(tooManyAliases, GenerationFixtures.population(2, 42)));

        assertThrows(ArithmeticException.class, () -> new SyntheticDatasetConfiguration(
                new DatasetIdentity("overflow", "1"), "authority", "a", "b",
                Integer.MAX_VALUE, 1, 0, 0, 1, "v1"));
        assertThrows(ArithmeticException.class, () -> new SyntheticDatasetConfiguration(
                new DatasetIdentity("alias-overflow", "1"), "authority", "a", "b",
                0, 0, Integer.MAX_VALUE, 0, 1, "v1"));
    }

    @Test
    void contentFingerprintChangesWhenCanonicalContentChanges() {
        SanctionsDataset dataset = GenerationFixtures.dataset(3).canonicalDataset();
        var firstEntity = dataset.entities().getFirst();
        var changedDesignation = new screeninglab.domain.sanctions.ListedEntity(firstEntity.identity(),
                firstEntity.names(), List.of(new screeninglab.domain.sanctions.Designation("different", "value")));
        var changedEntities = new java.util.ArrayList<>(dataset.entities());
        changedEntities.set(0, changedDesignation);
        SanctionsDataset changed = new SanctionsDataset(dataset.identity(), changedEntities);

        assertNotEquals(SyntheticSanctionsGenerator.contentFingerprint(dataset),
                SyntheticSanctionsGenerator.contentFingerprint(changed));
    }
}
