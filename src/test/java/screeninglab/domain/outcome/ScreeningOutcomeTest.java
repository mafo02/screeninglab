package screeninglab.domain.outcome;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.ArrayList;
import java.util.List;
import org.junit.jupiter.api.Test;
import screeninglab.domain.DomainFixtures;

class ScreeningOutcomeTest {
    @Test
    void acceptsValidStatusDecisionCombinationsAndRejectsInvalidOnes() {
        EvaluationAttribution attribution = DomainFixtures.attribution();
        ScreeningFinding finding = DomainFixtures.finding();

        assertEquals(ExecutionStatus.COMPLETED, new ScreeningOutcome(
                ExecutionStatus.COMPLETED, ScreeningDecision.NO_FINDING, attribution, List.of()).status());
        assertEquals(ScreeningDecision.POTENTIAL_MATCH, new ScreeningOutcome(
                ExecutionStatus.COMPLETED, ScreeningDecision.POTENTIAL_MATCH, attribution, List.of(finding)).decision());
        assertEquals(ScreeningDecision.MATCH, new ScreeningOutcome(
                ExecutionStatus.COMPLETED, ScreeningDecision.MATCH, attribution, List.of(finding)).decision());
        for (ExecutionStatus status : List.of(ExecutionStatus.INCOMPLETE, ExecutionStatus.FAILED)) {
            assertEquals(ScreeningDecision.UNDETERMINED, new ScreeningOutcome(
                    status, ScreeningDecision.UNDETERMINED, attribution, List.of()).decision());
        }
        assertEquals(ScreeningDecision.UNDETERMINED, new ScreeningOutcome(
                ExecutionStatus.REJECTED, ScreeningDecision.UNDETERMINED,
                new UnavailableAttribution("not admitted"), List.of()).decision());
        assertTrue(new ScreeningOutcome(
                ExecutionStatus.FAILED, ScreeningDecision.UNDETERMINED,
                new UnavailableAttribution("evaluation never started"), List.of()).findings().isEmpty());

        for (ExecutionStatus status : ExecutionStatus.values()) {
            for (ScreeningDecision decision : ScreeningDecision.values()) {
                boolean valid = switch (status) {
                    case COMPLETED -> decision != ScreeningDecision.UNDETERMINED;
                    case INCOMPLETE, FAILED, REJECTED -> decision == ScreeningDecision.UNDETERMINED;
                };
                if (!valid) {
                    assertThrows(IllegalArgumentException.class, () -> new ScreeningOutcome(
                            status, decision,
                            status == ExecutionStatus.REJECTED
                                    ? new UnavailableAttribution("not admitted") : attribution,
                            List.of()));
                } else {
                    List<ScreeningFinding> findings = status == ExecutionStatus.COMPLETED
                            && decision != ScreeningDecision.NO_FINDING
                                    ? List.of(DomainFixtures.finding()) : List.of();
                    new ScreeningOutcome(status, decision,
                            status == ExecutionStatus.REJECTED
                                    ? new UnavailableAttribution("not admitted") : attribution,
                            findings);
                }
            }
        }
    }

    @Test
    void incompleteOutcomeRetainsPositiveEvidenceAndCopiesFindings() {
        List<ScreeningFinding> findings = new ArrayList<>(List.of(DomainFixtures.finding()));
        ScreeningOutcome outcome = new ScreeningOutcome(
                ExecutionStatus.INCOMPLETE, ScreeningDecision.UNDETERMINED,
                DomainFixtures.attribution(), findings);
        findings.clear();

        assertEquals(1, outcome.findings().size());
        assertEquals("  Acme, Inc.  ", outcome.findings().getFirst().evidence().getFirst().subjectName().value());
        assertThrows(UnsupportedOperationException.class, () -> outcome.findings().clear());
    }

    @Test
    void failedOutcomeNeverRetainsFindingsAndPreservesAttributionAfterEvaluationStarts() {
        EvaluationAttribution attribution = DomainFixtures.attribution();
        ScreeningOutcome failedAfterStart = new ScreeningOutcome(
                ExecutionStatus.FAILED, ScreeningDecision.UNDETERMINED, attribution, List.of());
        assertEquals(attribution, failedAfterStart.attribution());

        assertThrows(IllegalArgumentException.class, () -> new ScreeningOutcome(
                ExecutionStatus.FAILED, ScreeningDecision.UNDETERMINED,
                attribution, List.of(DomainFixtures.finding())));
        assertThrows(IllegalArgumentException.class, () -> new ScreeningOutcome(
                ExecutionStatus.FAILED, ScreeningDecision.UNDETERMINED,
                new UnavailableAttribution("evaluation never started"), List.of(DomainFixtures.finding())));
    }

    @Test
    void distinguishesUnavailableAttributionAndRequiresEvidenceForFindings() {
        assertThrows(IllegalArgumentException.class, () -> new ScreeningOutcome(
                ExecutionStatus.COMPLETED, ScreeningDecision.NO_FINDING,
                new UnavailableAttribution("not evaluated"), List.of()));
        assertThrows(IllegalArgumentException.class, () -> new ScreeningOutcome(
                ExecutionStatus.REJECTED, ScreeningDecision.UNDETERMINED,
                DomainFixtures.attribution(), List.of()));
        assertThrows(IllegalArgumentException.class, () -> new ScreeningOutcome(
                ExecutionStatus.INCOMPLETE, ScreeningDecision.UNDETERMINED,
                new UnavailableAttribution("evaluation never started"), List.of()));
        assertThrows(IllegalArgumentException.class, () -> new ScreeningFinding(
                DomainFixtures.SUBJECT_ID, DomainFixtures.LISTED_ID, List.of()));
        assertEquals(DomainFixtures.finding(), DomainFixtures.finding());
    }

    @Test
    void carriesVersionedAttributionAndHasStructuralValueEquality() {
        EvaluationAttribution attribution = DomainFixtures.attribution();
        assertEquals("3", attribution.policy().version());
        assertEquals("2026-12-15T00:00Z", attribution.snapshot().version());
        assertEquals("1", attribution.engine().version());

        ScreeningOutcome outcome = new ScreeningOutcome(
                ExecutionStatus.COMPLETED, ScreeningDecision.MATCH, attribution,
                List.of(DomainFixtures.finding()));
        assertEquals(outcome, new ScreeningOutcome(
                ExecutionStatus.COMPLETED, ScreeningDecision.MATCH,
                DomainFixtures.attribution(), List.of(DomainFixtures.finding())));
    }
}
