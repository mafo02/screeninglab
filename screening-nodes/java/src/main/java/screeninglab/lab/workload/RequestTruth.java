package screeninglab.lab.workload;

import java.util.List;
import java.util.Objects;
import screeninglab.domain.input.RequestId;
import screeninglab.domain.sanctions.DatasetIdentity;

/** Request-level identity ground truth relative to one generated sanctions dataset. */
public record RequestTruth(
        RequestId requestId,
        DatasetIdentity datasetIdentity,
        String datasetContentFingerprint,
        List<SubjectTruth> subjects) {
    public RequestTruth {
        Objects.requireNonNull(requestId, "requestId");
        Objects.requireNonNull(datasetIdentity, "datasetIdentity");
        Objects.requireNonNull(datasetContentFingerprint, "datasetContentFingerprint");
        subjects = List.copyOf(Objects.requireNonNull(subjects, "subjects"));
        if (datasetContentFingerprint.isBlank()) {
            throw new IllegalArgumentException("datasetContentFingerprint must not be blank");
        }
    }
}
