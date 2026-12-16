package screeninglab.domain.policy;

import java.util.Collection;
import java.util.Comparator;
import java.util.List;
import java.util.Objects;
import java.util.Set;
import java.util.TreeSet;
import java.util.Collections;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.normalization.NormalizationMode;

/** Versioned, data-only selection of roles, datasets and supported strategies. */
public record ScreeningProfile(
        PolicyReference identity,
        Set<SubjectRole> applicableRoles,
        Set<SubjectRole> requiredRoles,
        List<DatasetIdentity> datasets,
        Set<MatchingStrategy> strategies,
        NormalizationMode normalizationMode) {
    public ScreeningProfile {
        Objects.requireNonNull(identity, "identity");
        applicableRoles = immutableRoles(applicableRoles);
        requiredRoles = immutableRoles(requiredRoles);
        datasets = List.copyOf(Objects.requireNonNull(datasets, "datasets"));
        strategies = Collections.unmodifiableSet(new TreeSet<>(Objects.requireNonNull(strategies, "strategies")));
        Objects.requireNonNull(normalizationMode, "normalizationMode");
    }

    public ScreeningProfile(PolicyReference identity, Set<SubjectRole> applicableRoles,
            List<DatasetIdentity> datasets, Set<MatchingStrategy> strategies) {
        this(identity, applicableRoles, Set.of(), datasets, strategies, NormalizationMode.IDENTITY);
    }

    private static Set<SubjectRole> immutableRoles(Collection<SubjectRole> roles) {
        Objects.requireNonNull(roles, "applicableRoles");
        TreeSet<SubjectRole> sorted = new TreeSet<>(Comparator.comparing(SubjectRole::value));
        for (SubjectRole role : roles) {
            sorted.add(Objects.requireNonNull(role, "applicable role"));
        }
        return Collections.unmodifiableSet(sorted);
    }
}
