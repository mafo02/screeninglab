package screeninglab.lab.session;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertSame;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import org.junit.jupiter.api.Test;

class LaboratorySessionTest {
    @Test
    void defaultsAreSmallAndDoNotGenerateDatasetOrWorkloadAtStartup() {
        LaboratorySession session = new LaboratorySession();

        assertEquals(1_000, session.population().size());
        assertEquals(100, session.configuration().dataset().recordCount());
        assertEquals(100, session.configuration().workload().requestCount());
        var roles = session.configuration().policies().get(0).applicableRoles();
        for (int i = 0; i < screeninglab.lab.workload.RequestProfile.STRESS.subjectCount(); i++)
            assertTrue(roles.contains(screeninglab.lab.workload.RequestProfile.STRESS.roleAt(i)));
        assertFalse(session.datasetReady());
        assertFalse(session.workloadReady());
        assertFalse(session.snapshotReady());
    }

    @Test
    void compilationPublishesImmutableSnapshotAndWorkloadOnlyEditsRetainIt() {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        var snapshot = session.compileSnapshot();
        assertTrue(session.snapshotReady());
        assertEquals(2, snapshot.policies().size());
        assertEquals(600, snapshot.preparedNameCount());
        session.setConfiguration(session.configuration().withValue("workload.seed", "987"));
        assertTrue(session.snapshotReady());
        assertEquals(snapshot, session.snapshot());
        session.setConfiguration(session.configuration().withValue("snapshot.id", "renamed"));
        assertFalse(session.snapshotReady());
    }

    @Test
    void policyChangesInvalidateOnlySnapshotAndValidationDoesNotPublish() {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        session.prepareWorkload();
        session.validatePolicies();
        assertFalse(session.snapshotReady());
        session.compileSnapshot();
        LaboratoryConfiguration current = session.configuration();
        var first = current.policies().get(0);
        var changed = new screeninglab.domain.policy.ScreeningProfile(first.identity(), first.applicableRoles(),
                first.requiredRoles(), first.datasets(), first.strategies(),
                screeninglab.normalization.NormalizationMode.IDENTITY);
        var policies = new java.util.ArrayList<>(current.policies());
        policies.set(0, changed);
        session.setConfiguration(new LaboratoryConfiguration(current.vocabularyVersion(), current.population(),
                current.dataset(), current.workload(), current.snapshotId(), policies));
        assertTrue(session.datasetReady());
        assertTrue(session.workloadReady());
        assertFalse(session.snapshotReady());
    }

    @Test
    void engineBindsToSnapshotSurvivesWorkloadEditsAndClearsOnSnapshotReplacement() {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        session.compileSnapshot();
        session.prepareWorkload();
        var engine = session.prepareEngine();
        assertTrue(session.engineReady());
        assertEquals(session.snapshot().manifest().identity(), engine.snapshot());

        session.setConfiguration(session.configuration().withValue("workload.seed", "777"));
        assertTrue(session.snapshotReady());
        assertTrue(session.engineReady());
        assertEquals(engine, session.engine());
        assertFalse(session.workloadReady());

        session.prepareWorkload();
        session.compileSnapshot();
        assertTrue(session.snapshotReady());
        assertFalse(session.engineReady());

        session.prepareEngine();
        session.setConfiguration(session.configuration().withValue("snapshot.id", "replacement"));
        assertFalse(session.snapshotReady());
        assertFalse(session.engineReady());

        session.generateDataset();
        assertFalse(session.snapshotReady());
        assertFalse(session.engineReady());
    }

    @Test
    void generationPreparationAndDirectInspectionPublishOnlyReadyValues() {
        LaboratorySession session = new LaboratorySession();

        assertThrows(IllegalStateException.class, session::requireDataset);
        session.generateDataset();
        assertTrue(session.datasetReady());
        assertFalse(session.workloadReady());
        session.prepareWorkload();
        assertTrue(session.workloadReady());
        assertNotNull(session.requireWorkload().requestAt(99));
    }

    @Test
    void workloadOnlyChangeInvalidatesWorkloadButRetainsDataset() {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        session.prepareWorkload();
        String oldDatasetFingerprint = session.dataset().contentFingerprint();

        session.setConfiguration(session.configuration().withValue("workload.seed", "987"));

        assertTrue(session.datasetReady());
        assertFalse(session.workloadReady());
        assertEquals(oldDatasetFingerprint, session.dataset().contentFingerprint());
    }

    @Test
    void datasetAndPopulationChangesInvalidateAllDependentValues() {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        session.prepareWorkload();
        session.setConfiguration(session.configuration().withValue("dataset.seed", "991"));
        assertFalse(session.datasetReady());
        assertFalse(session.workloadReady());

        session.generateDataset();
        session.prepareWorkload();
        session.setConfiguration(session.configuration().withValue("population.seed", "993"));
        assertFalse(session.datasetReady());
        assertFalse(session.workloadReady());
    }

    @Test
    void invalidEditDoesNotChangeEffectiveConfigurationOrExistingState() {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        session.prepareWorkload();
        session.compileSnapshot();
        var engine = session.prepareEngine();
        LaboratoryConfiguration before = session.configuration();
        String fingerprint = session.dataset().contentFingerprint();

        assertThrows(IllegalArgumentException.class,
                () -> session.setConfiguration(before.withValue("population.people", "-1")));
        assertEquals(before, session.configuration());
        assertEquals(fingerprint, session.dataset().contentFingerprint());
        assertTrue(session.workloadReady());
        assertTrue(session.snapshotReady());
        assertSame(engine, session.engine());
    }

    @Test
    void infeasibleWorkloadEditPreservesPreviouslyPreparedState() {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        session.prepareWorkload();
        LaboratoryConfiguration before = session.configuration();
        String oldFingerprint = session.workload().configurationFingerprint();

        assertThrows(IllegalArgumentException.class,
                () -> session.setConfiguration(before.withValue("workload.profile", "MINIMAL")));

        assertEquals(before, session.configuration());
        assertTrue(session.datasetReady());
        assertTrue(session.workloadReady());
        assertEquals(oldFingerprint, session.workload().configurationFingerprint());
    }

    @Test
    void infeasibleDatasetEditIsRejectedWithoutReplacingValidState() {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        session.prepareWorkload();
        LaboratoryConfiguration before = session.configuration();
        String oldFingerprint = session.dataset().contentFingerprint();

        assertThrows(IllegalArgumentException.class,
                () -> session.setConfiguration(before.withValue("dataset.source-a-records", "2000")));

        assertEquals(before, session.configuration());
        assertTrue(session.datasetReady());
        assertTrue(session.workloadReady());
        assertEquals(oldFingerprint, session.dataset().contentFingerprint());
    }

    @Test
    void largeWorkloadCanBeInspectedDirectlyAtHighOrdinal() {
        LaboratoryConfiguration configuration = LaboratoryConfiguration.defaults()
                .withValue("workload.scenario.clean-negative", "999923");
        LaboratorySession session = new LaboratorySession(configuration);
        session.generateDataset();
        session.prepareWorkload();

        assertEquals(1_000_000, session.workload().size());
        assertEquals(999_999, session.workload().requestAt(999_999).ordinal());
    }

    @Test
    void laboratoryConfigurationAppliesExplicitResourceBounds() {
        LaboratoryConfiguration defaults = LaboratoryConfiguration.defaults();
        assertThrows(IllegalArgumentException.class,
                () -> defaults.withValue("population.people", "10000001"));
        assertThrows(IllegalArgumentException.class,
                () -> defaults.withValue("dataset.source-a-records", "99961"));
        assertThrows(IllegalArgumentException.class,
                () -> defaults.withValue("workload.scenario.clean-negative", "1000000000"));
        assertThrows(IllegalArgumentException.class,
                () -> defaults.withValue("population.aliases", "101"));
        assertThrows(IllegalArgumentException.class,
                () -> defaults.withValue("workload.id", "x".repeat(LaboratoryConfiguration.MAX_TEXT_FIELD_CHARS + 1)));
    }
}
