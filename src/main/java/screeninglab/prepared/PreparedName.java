package screeninglab.prepared;

import java.util.Objects;
import screeninglab.domain.identity.IdentityName;

/** Original name assertion paired with its immutable comparison value. */
public record PreparedName(IdentityName original, String comparisonValue) {
    public PreparedName {
        Objects.requireNonNull(original, "original");
        Objects.requireNonNull(comparisonValue, "comparisonValue");
        if (comparisonValue.isBlank()) throw new IllegalArgumentException("comparisonValue must not be blank");
    }
}
