package screeninglab.domain.input;

import java.util.List;
import java.util.Objects;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.identity.SubjectId;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.identity.SubjectType;

/** Canonical subject data, independent of message formats and transports. */
public record ScreeningSubject(
        SubjectId id,
        SubjectType type,
        SubjectRole role,
        List<IdentityName> names) {
    public ScreeningSubject {
        Objects.requireNonNull(id, "id");
        Objects.requireNonNull(type, "type");
        Objects.requireNonNull(role, "role");
        names = List.copyOf(Objects.requireNonNull(names, "names"));
    }
}
