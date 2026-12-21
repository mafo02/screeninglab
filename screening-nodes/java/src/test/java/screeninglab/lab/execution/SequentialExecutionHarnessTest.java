package screeninglab.lab.execution;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.ArrayList;
import java.util.List;
import org.junit.jupiter.api.Test;
import screeninglab.domain.identity.EngineIdentity;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.domain.outcome.ExecutionStatus;
import screeninglab.domain.outcome.ScreeningDecision;
import screeninglab.domain.outcome.EvaluationAttribution;
import screeninglab.domain.outcome.UnavailableAttribution;
import screeninglab.domain.outcome.ExecutionStatus;
import screeninglab.domain.outcome.ScreeningDecision;
import screeninglab.domain.outcome.EvaluationAttribution;
import screeninglab.domain.outcome.UnavailableAttribution;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.lab.session.LaboratorySession;
import screeninglab.prepared.CompiledSnapshot;
import screeninglab.screening.ScreeningEngine;

class SequentialExecutionHarnessTest {
    @Test
    void evaluatesBoundedRangeOnceInOrderAndReconcilesSyntheticPairMetrics() {
        LaboratorySession session = preparedSession();
        List<Long> ordinals = new ArrayList<>();
        RunSummary summary = new SequentialExecutionHarness().execute(session.engine(), session.snapshot(),
                session.workload(), 10, 5, (ordinal, outcome) -> ordinals.add(ordinal));

        assertEquals(List.of(10L, 11L, 12L, 13L, 14L), ordinals);
        assertEquals(5, summary.attemptedCount());
        assertEquals(5, summary.completedCount());
        assertTrue(summary.runComplete());
        assertEquals(5, summary.statuses().values().stream().mapToLong(Long::longValue).sum());
        assertEquals(5, summary.decisions().values().stream().mapToLong(Long::longValue).sum());
        assertEquals(2_000, summary.identityMetrics().eligiblePairs());
        assertEquals(summary.identityMetrics().eligiblePairs(), summary.identityMetrics().truePositives()
                + summary.identityMetrics().falsePositives() + summary.identityMetrics().falseNegatives()
                + summary.identityMetrics().trueNegatives());
        assertTrue(summary.identityMetrics().available());
        assertEquals("reference-screening-engine:1", summary.engineIdentity());
        assertEquals(session.snapshot().manifest().semanticFingerprint(), summary.semanticFingerprint());
        assertEquals(session.configuration().workload().policy(), summary.policy());
        assertEquals(session.workload().configurationFingerprint(), summary.workloadConfigurationFingerprint());
    }

    @Test
    void abortingEngineCallCarriesAnIncompletePartialSummary() {
        LaboratorySession session = preparedSession();
        ScreeningEngine throwsOnSecond = new ScreeningEngine() {
            @Override public EngineIdentity identity() { return new EngineIdentity("test-throwing", "1"); }
            @Override public SnapshotIdentity snapshot() { return session.snapshot().manifest().identity(); }
            @Override public ScreeningOutcome evaluate(ScreeningRequest request) {
                if (request.id().value().endsWith("/1")) throw new IllegalStateException("injected evaluator failure");
                return session.engine().evaluate(request);
            }
        };

        RunAbortedException failure = assertThrows(RunAbortedException.class, () ->
                new SequentialExecutionHarness().execute(throwsOnSecond, session.snapshot(), session.workload(), 0, 4,
                        (ordinal, outcome) -> { }));

        assertEquals(1, failure.ordinal());
        assertEquals(2, failure.partialSummary().attemptedCount());
        assertEquals(1, failure.partialSummary().completedCount());
        assertFalse(failure.partialSummary().runComplete());
        assertTrue(failure.getMessage().contains("ordinal 1"));
    }

    @Test
    void rejectsInvalidRangeAndIncompatibleSnapshotBeforeEvaluation() {
        LaboratorySession session = preparedSession();
        assertThrows(IllegalArgumentException.class, () ->
                new SequentialExecutionHarness().execute(session.engine(), session.snapshot(), session.workload(), 0, 0,
                        (ordinal, outcome) -> { }));
        assertThrows(IllegalArgumentException.class, () ->
                new SequentialExecutionHarness().execute(session.engine(), session.snapshot(), session.workload(), Long.MAX_VALUE, 1,
                        (ordinal, outcome) -> { }));
        ScreeningEngine wrongSnapshot = new ScreeningEngine() {
            @Override public EngineIdentity identity() { return session.engine().identity(); }
            @Override public SnapshotIdentity snapshot() { return new SnapshotIdentity("wrong", "1"); }
            @Override public ScreeningOutcome evaluate(ScreeningRequest request) { throw new AssertionError("must not execute"); }
        };
        assertThrows(IllegalArgumentException.class, () ->
                new SequentialExecutionHarness().execute(wrongSnapshot, session.snapshot(), session.workload(), 0, 1,
                        (ordinal, outcome) -> { }));
    }

    @Test
    void zeroDenominatorsAreUndefined() {
        SyntheticIdentityMetrics metrics = new SyntheticIdentityMetrics(true, null,
                7, 0, 0, 0, 0, 0, 7, 0, 0, 0);
        assertEquals("undefined", metrics.precision());
        assertEquals("undefined", metrics.recall());
    }

    @Test
    void collisionFindingsRemainSeparateFromUnlistedSyntheticIdentityTruth() {
        LaboratorySession session = preparedSession();
        RunSummary summary = new SequentialExecutionHarness().execute(session.engine(), session.snapshot(),
                session.workload(), 0, 1, (ordinal, outcome) -> { });
        SyntheticIdentityMetrics metrics = summary.identityMetrics();
        assertEquals(0, metrics.expectedPositivePairs());
        assertEquals(2, metrics.observedPositivePairs());
        assertEquals(2, metrics.falsePositives());
        assertEquals(0, metrics.truePositives());
    }

    @Test
    void incompleteRejectedAndFailedReturnedOutcomesAreCountedButExcludedFromIdentityMetrics() {
        LaboratorySession session = preparedSession();
        ScreeningEngine variedOutcomes = new ScreeningEngine() {
            @Override public EngineIdentity identity() { return new EngineIdentity("test-statuses", "1"); }
            @Override public SnapshotIdentity snapshot() { return session.snapshot().manifest().identity(); }
            @Override public ScreeningOutcome evaluate(ScreeningRequest request) {
                ScreeningOutcome reference = session.engine().evaluate(request);
                String id = request.id().value();
                if (id.endsWith("/0")) return new ScreeningOutcome(ExecutionStatus.INCOMPLETE,
                        ScreeningDecision.UNDETERMINED, reference.attribution(), List.of());
                if (id.endsWith("/1")) return new ScreeningOutcome(ExecutionStatus.REJECTED,
                        ScreeningDecision.UNDETERMINED, new UnavailableAttribution("unknown policy"), List.of());
                if (id.endsWith("/2")) return new ScreeningOutcome(ExecutionStatus.FAILED,
                        ScreeningDecision.UNDETERMINED, reference.attribution(), List.of());
                return reference;
            }
        };
        RunSummary summary = new SequentialExecutionHarness().execute(variedOutcomes, session.snapshot(), session.workload(),
                0, 4, (ordinal, outcome) -> { });
        assertTrue(summary.runComplete());
        assertEquals(1, summary.statuses().get(ExecutionStatus.INCOMPLETE));
        assertEquals(1, summary.statuses().get(ExecutionStatus.REJECTED));
        assertEquals(1, summary.statuses().get(ExecutionStatus.FAILED));
        assertEquals(1, summary.identityMetrics().excludedIncomplete());
        assertEquals(1, summary.identityMetrics().excludedRejected());
        assertEquals(1, summary.identityMetrics().excludedFailed());
        assertEquals(400, summary.identityMetrics().eligiblePairs());
    }

    private static LaboratorySession preparedSession() {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        session.compileSnapshot();
        session.prepareWorkload();
        session.prepareEngine();
        return session;
    }
}
