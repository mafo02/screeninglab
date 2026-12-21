package screeninglab.lab.execution;

import java.util.Collections;
import java.util.EnumMap;
import java.util.Map;
import screeninglab.domain.outcome.ExecutionStatus;
import screeninglab.domain.outcome.ScreeningDecision;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.snapshot.SnapshotIdentity;

/** Deterministic attribution and aggregate counts for one sequential run. */
public record RunSummary(String engineIdentity, SnapshotIdentity snapshot, String semanticFingerprint, PolicyReference policy,
        String workloadConfigurationFingerprint, long startOrdinal, long requestedCount,
        long attemptedCount, long completedCount, boolean runComplete,
        Map<ExecutionStatus, Long> statuses, Map<ScreeningDecision, Long> decisions,
        SyntheticIdentityMetrics identityMetrics) {
    public RunSummary {
        statuses = immutable(ExecutionStatus.class, statuses);
        decisions = immutable(ScreeningDecision.class, decisions);
        java.util.Objects.requireNonNull(policy, "policy");
        if (attemptedCount < 0 || completedCount < 0 || completedCount > attemptedCount
                || attemptedCount > requestedCount) throw new IllegalArgumentException("invalid run counts");
        if (runComplete && (attemptedCount != requestedCount || completedCount != requestedCount))
            throw new IllegalArgumentException("complete run must process the requested range");
    }

    private static <E extends Enum<E>> Map<E, Long> immutable(Class<E> type, Map<E, Long> values) {
        EnumMap<E, Long> copy = new EnumMap<>(type);
        copy.putAll(values);
        return Collections.unmodifiableMap(copy);
    }
}
