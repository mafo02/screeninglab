package screeninglab.lab.workload;

import java.util.Objects;
import screeninglab.domain.input.ScreeningRequest;

/** Canonical request plus its laboratory-only primary scenario and identity truth. */
public record GeneratedRequest(
        long ordinal,
        String workloadConfigurationFingerprint,
        Scenario scenario,
        ScreeningRequest request,
        RequestTruth truth) {
    public GeneratedRequest {
        if (ordinal < 0) {
            throw new IllegalArgumentException("ordinal must not be negative");
        }
        Objects.requireNonNull(workloadConfigurationFingerprint, "workloadConfigurationFingerprint");
        if (workloadConfigurationFingerprint.isBlank()) {
            throw new IllegalArgumentException("workloadConfigurationFingerprint must not be blank");
        }
        Objects.requireNonNull(scenario, "scenario");
        Objects.requireNonNull(request, "request");
        Objects.requireNonNull(truth, "truth");
        if (!request.id().equals(truth.requestId())) {
            throw new IllegalArgumentException("request and truth identifiers must agree");
        }
        if (request.subjects().size() != truth.subjects().size()) {
            throw new IllegalArgumentException("request and truth subject counts must agree");
        }
        for (int position = 0; position < request.subjects().size(); position++) {
            if (!request.subjects().get(position).id().equals(truth.subjects().get(position).subjectId())) {
                throw new IllegalArgumentException("request and truth subject positions must agree");
            }
        }
    }
}
