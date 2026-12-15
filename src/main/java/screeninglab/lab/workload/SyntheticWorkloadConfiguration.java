package screeninglab.lab.workload;

import java.time.Instant;
import java.util.Collections;
import java.util.EnumMap;
import java.util.Map;
import java.util.Objects;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.input.ScreeningPurpose;

/** Explicit reproducible settings for one finite random-access workload. */
public record SyntheticWorkloadConfiguration(
        String workloadId,
        int requestCount,
        long seed,
        String generatorVersion,
        RequestProfile profile,
        PolicyReference policy,
        ScreeningPurpose purpose,
        Instant firstEvaluationTime,
        long evaluationIntervalMillis,
        Map<Scenario, Integer> scenarioCounts) {
    public SyntheticWorkloadConfiguration {
        Objects.requireNonNull(workloadId, "workloadId");
        Objects.requireNonNull(generatorVersion, "generatorVersion");
        Objects.requireNonNull(profile, "profile");
        Objects.requireNonNull(policy, "policy");
        Objects.requireNonNull(purpose, "purpose");
        Objects.requireNonNull(firstEvaluationTime, "firstEvaluationTime");
        if (workloadId.isBlank() || generatorVersion.isBlank()) {
            throw new IllegalArgumentException("workloadId and generatorVersion must not be blank");
        }
        if (requestCount < 0 || evaluationIntervalMillis < 0) {
            throw new IllegalArgumentException("requestCount and evaluationIntervalMillis must not be negative");
        }
        Objects.requireNonNull(scenarioCounts, "scenarioCounts");
        EnumMap<Scenario, Integer> copy = new EnumMap<>(Scenario.class);
        int total = 0;
        for (Scenario scenario : Scenario.values()) {
            Integer count = scenarioCounts.containsKey(scenario)
                    ? Objects.requireNonNull(scenarioCounts.get(scenario), "scenario count") : 0;
            if (count < 0) {
                throw new IllegalArgumentException("scenario count must not be negative: " + scenario);
            }
            total = Math.addExact(total, count);
            copy.put(scenario, count);
        }
        for (Scenario scenario : scenarioCounts.keySet()) {
            Objects.requireNonNull(scenario, "scenarioCounts key");
        }
        if (total != requestCount) {
            throw new IllegalArgumentException("scenario counts must sum exactly to requestCount");
        }
        scenarioCounts = Collections.unmodifiableMap(copy);
    }
}
