package screeninglab.lab.synthetic.population;

import java.util.List;
import java.util.Objects;
import screeninglab.domain.identity.SubjectType;

/** Laboratory identity with source-independent primary and alternative representations. */
public record SyntheticIdentity(
        SyntheticIdentityId id,
        SubjectType type,
        String primaryName,
        List<String> aliases) {
    public SyntheticIdentity {
        Objects.requireNonNull(id, "id");
        Objects.requireNonNull(type, "type");
        Objects.requireNonNull(primaryName, "primaryName");
        if (primaryName.isBlank()) {
            throw new IllegalArgumentException("primaryName must not be blank");
        }
        aliases = List.copyOf(Objects.requireNonNull(aliases, "aliases"));
        if (aliases.stream().anyMatch(String::isBlank)) {
            throw new IllegalArgumentException("aliases must not contain blank names");
        }
        if (type != SubjectType.PERSON && type != SubjectType.ORGANISATION) {
            throw new IllegalArgumentException("synthetic identities must be persons or organisations");
        }
    }
}
