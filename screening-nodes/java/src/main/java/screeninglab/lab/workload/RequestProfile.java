package screeninglab.lab.workload;

import java.util.Objects;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.identity.SubjectType;

/** Fixed request shapes required by M1.2. */
public enum RequestProfile {
    MINIMAL(1),
    TYPICAL(4),
    COMPLEX(8),
    STRESS(32);

    private static final String[] CORE_ROLES = {
            "debtor", "creditor", "debtor-agent", "creditor-agent",
            "intermediary-agent", "remittance", "ultimate-debtor", "ultimate-creditor"
    };
    private final int subjectCount;

    RequestProfile(int subjectCount) {
        this.subjectCount = subjectCount;
    }

    public int subjectCount() {
        return subjectCount;
    }

    public SubjectRole roleAt(int position) {
        checkPosition(position);
        String role = position < CORE_ROLES.length ? CORE_ROLES[position] : "related-party-" + (position + 1);
        return new SubjectRole(role);
    }

    public SubjectType typeAt(int position, SubjectType identityType) {
        checkPosition(position);
        Objects.requireNonNull(identityType, "identityType");
        if (position == 2 || position == 3 || position == 4) {
            return SubjectType.FINANCIAL_INSTITUTION;
        }
        if (position == 5) {
            return SubjectType.TEXT;
        }
        return identityType;
    }

    public boolean requiresOrganisationAt(int position) {
        checkPosition(position);
        return position == 2 || position == 3 || position == 4;
    }

    public int organisationPositionCount() {
        int count = 0;
        for (int position = 0; position < subjectCount; position++) {
            if (requiresOrganisationAt(position)) {
                count++;
            }
        }
        return count;
    }

    private void checkPosition(int position) {
        if (position < 0 || position >= subjectCount) {
            throw new IndexOutOfBoundsException("subject position out of range: " + position);
        }
    }
}
