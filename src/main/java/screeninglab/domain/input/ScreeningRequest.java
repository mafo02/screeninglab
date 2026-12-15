package screeninglab.domain.input;

import java.util.List;
import java.util.Objects;

/** Complete canonical input for one synchronous screening evaluation. */
public record ScreeningRequest(
        RequestId id,
        SourceReference sourceReference,
        EvaluationContext context,
        ScreeningPurpose purpose,
        PolicyReference policy,
        List<ScreeningSubject> subjects) {
    public ScreeningRequest {
        Objects.requireNonNull(id, "id");
        Objects.requireNonNull(sourceReference, "sourceReference");
        Objects.requireNonNull(context, "context");
        Objects.requireNonNull(purpose, "purpose");
        Objects.requireNonNull(policy, "policy");
        subjects = List.copyOf(Objects.requireNonNull(subjects, "subjects"));
    }
}
