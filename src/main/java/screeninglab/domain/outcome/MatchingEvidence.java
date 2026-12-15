package screeninglab.domain.outcome;

import java.util.Objects;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.policy.MatchingStrategy;

/** Mandatory, attributable observation supporting a finding. */
public record MatchingEvidence(
        IdentityName subjectName,
        IdentityName listedName,
        MatchingStrategy strategy) {
    public MatchingEvidence {
        Objects.requireNonNull(subjectName, "subjectName");
        Objects.requireNonNull(listedName, "listedName");
        Objects.requireNonNull(strategy, "strategy");
    }
}
