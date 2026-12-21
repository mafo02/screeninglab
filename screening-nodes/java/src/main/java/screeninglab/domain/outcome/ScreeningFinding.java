package screeninglab.domain.outcome;

import java.util.List;
import java.util.Objects;
import screeninglab.domain.identity.SubjectId;
import screeninglab.domain.sanctions.SourceIdentity;

/** A policy-relevant finding attributed to one subject and one source record. */
public record ScreeningFinding(
        SubjectId subjectId,
        SourceIdentity listedEntity,
        List<MatchingEvidence> evidence) {
    public ScreeningFinding {
        Objects.requireNonNull(subjectId, "subjectId");
        Objects.requireNonNull(listedEntity, "listedEntity");
        evidence = List.copyOf(Objects.requireNonNull(evidence, "evidence"));
        if (evidence.isEmpty()) {
            throw new IllegalArgumentException("a finding must contain matching evidence");
        }
    }
}
