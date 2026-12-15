package screeninglab.domain.sanctions;

import java.util.List;
import java.util.Objects;
import screeninglab.domain.identity.IdentityName;

/** One source-specific listed record; no cross-source identity is inferred. */
public record ListedEntity(
        SourceIdentity identity,
        List<IdentityName> names,
        List<Designation> designations) {
    public ListedEntity {
        Objects.requireNonNull(identity, "identity");
        names = List.copyOf(Objects.requireNonNull(names, "names"));
        designations = List.copyOf(Objects.requireNonNull(designations, "designations"));
    }
}
