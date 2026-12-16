package screeninglab.prepared;

import java.util.Collections;
import java.util.List;
import java.util.Set;
import java.util.TreeSet;
import java.util.Comparator;
import java.util.Objects;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.normalization.NormalizationMode;

/** Fully resolved immutable policy semantics. */
public record CompiledPolicy(PolicyReference identity, Set<SubjectRole> applicableRoles,
        Set<SubjectRole> requiredRoles, List<PreparedDataset> datasets,
        Set<MatchingStrategy> strategies, NormalizationMode normalizationMode, String contentFingerprint) {
    public CompiledPolicy {
        Objects.requireNonNull(identity, "identity");
        TreeSet<SubjectRole> applicable = new TreeSet<>(Comparator.comparing(SubjectRole::value));
        applicable.addAll(Objects.requireNonNull(applicableRoles, "applicableRoles"));
        applicableRoles = Collections.unmodifiableSet(applicable);
        TreeSet<SubjectRole> required = new TreeSet<>(Comparator.comparing(SubjectRole::value));
        required.addAll(Objects.requireNonNull(requiredRoles, "requiredRoles"));
        requiredRoles = Collections.unmodifiableSet(required);
        datasets = List.copyOf(Objects.requireNonNull(datasets, "datasets"));
        strategies = Collections.unmodifiableSet(new TreeSet<>(Objects.requireNonNull(strategies, "strategies")));
        Objects.requireNonNull(normalizationMode, "normalizationMode");
        Objects.requireNonNull(contentFingerprint, "contentFingerprint");
    }
}
