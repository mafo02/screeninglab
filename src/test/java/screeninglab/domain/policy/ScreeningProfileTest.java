package screeninglab.domain.policy;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import org.junit.jupiter.api.Test;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.sanctions.DatasetIdentity;

class ScreeningProfileTest {
    @Test
    void copiesCollectionsAndCanonicalisesRoleOrder() {
        Set<SubjectRole> roles = new HashSet<>(Set.of(new SubjectRole("creditor"), new SubjectRole("debtor")));
        List<DatasetIdentity> datasets = new ArrayList<>(List.of(new DatasetIdentity("sanctions", "8")));
        ScreeningProfile profile = new ScreeningProfile(new PolicyReference("p", "2"), roles, datasets,
                Set.of(MatchingStrategy.EXACT_NAME));
        roles.clear();
        datasets.clear();

        assertEquals(List.of(new SubjectRole("creditor"), new SubjectRole("debtor")),
                profile.applicableRoles().stream().toList());
        assertEquals(List.of(new DatasetIdentity("sanctions", "8")), profile.datasets());
        assertThrows(UnsupportedOperationException.class, () -> profile.applicableRoles().clear());
        assertThrows(UnsupportedOperationException.class, () -> profile.datasets().clear());
        assertThrows(UnsupportedOperationException.class, () -> profile.strategies().clear());
    }

    @Test
    void requiresSelections() {
        assertThrows(IllegalArgumentException.class, () -> new ScreeningProfile(
                new PolicyReference("p", "1"), Set.of(), List.of(new DatasetIdentity("d", "1")),
                Set.of(MatchingStrategy.EXACT_NAME)));
        assertThrows(IllegalArgumentException.class, () -> new ScreeningProfile(
                new PolicyReference("p", "1"), Set.of(new SubjectRole("debtor")), List.of(),
                Set.of(MatchingStrategy.EXACT_NAME)));
    }
}
