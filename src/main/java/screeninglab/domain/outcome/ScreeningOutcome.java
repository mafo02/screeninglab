package screeninglab.domain.outcome;

import java.util.List;
import java.util.Objects;

/** Immutable evaluation result with status, decision and attribution kept distinct. */
public record ScreeningOutcome(
        ExecutionStatus status,
        ScreeningDecision decision,
        OutcomeAttribution attribution,
        List<ScreeningFinding> findings) {
    public ScreeningOutcome {
        Objects.requireNonNull(status, "status");
        Objects.requireNonNull(decision, "decision");
        Objects.requireNonNull(attribution, "attribution");
        findings = List.copyOf(Objects.requireNonNull(findings, "findings"));

        if (status == ExecutionStatus.COMPLETED || status == ExecutionStatus.INCOMPLETE) {
            require(attribution instanceof EvaluationAttribution,
                    status + " outcomes require complete evaluation attribution");
        }
        if (status == ExecutionStatus.FAILED) {
            require(findings.isEmpty(), "failed outcomes cannot contain findings; use incomplete for partial results");
        }
        if (status == ExecutionStatus.REJECTED) {
            require(attribution instanceof UnavailableAttribution,
                    "rejected outcomes require explicit unavailable attribution");
            require(findings.isEmpty(), "rejected outcomes cannot contain findings");
        }

        switch (status) {
            case COMPLETED -> {
                require(decision != ScreeningDecision.UNDETERMINED,
                        "completed outcomes must have a determined decision");
                require((decision == ScreeningDecision.NO_FINDING) == findings.isEmpty(),
                        "completed findings must agree with the screening decision");
            }
            case INCOMPLETE, FAILED, REJECTED -> require(decision == ScreeningDecision.UNDETERMINED,
                    status + " outcomes must be undetermined");
        }
    }

    private static void require(boolean condition, String message) {
        if (!condition) {
            throw new IllegalArgumentException(message);
        }
    }
}
