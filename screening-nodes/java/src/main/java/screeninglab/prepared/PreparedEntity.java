package screeninglab.prepared;

import java.util.List;
import java.util.Objects;
import screeninglab.domain.sanctions.ListedEntity;

/** One canonical source record and its names in canonical order. */
public record PreparedEntity(ListedEntity original, List<PreparedName> names) {
    public PreparedEntity {
        Objects.requireNonNull(original, "original");
        names = List.copyOf(Objects.requireNonNull(names, "names"));
    }
}
