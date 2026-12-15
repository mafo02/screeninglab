package screeninglab.lab.workload;

import java.util.HashSet;
import java.util.List;
import java.util.Objects;
import screeninglab.domain.identity.SubjectId;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.lab.synthetic.population.SyntheticIdentityId;

/** Identity relationship for one canonical subject position, separate from the request. */
public record SubjectTruth(
        SubjectId subjectId,
        SyntheticIdentityId syntheticIdentityId,
        List<SourceIdentity> sourceIdentities) {
    public SubjectTruth {
        Objects.requireNonNull(subjectId, "subjectId");
        Objects.requireNonNull(syntheticIdentityId, "syntheticIdentityId");
        sourceIdentities = List.copyOf(Objects.requireNonNull(sourceIdentities, "sourceIdentities"));
        if (new HashSet<>(sourceIdentities).size() != sourceIdentities.size()) {
            throw new IllegalArgumentException("sourceIdentities must not contain duplicates");
        }
    }

    public boolean listed() {
        return !sourceIdentities.isEmpty();
    }
}
