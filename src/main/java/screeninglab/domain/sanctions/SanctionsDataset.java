package screeninglab.domain.sanctions;

import java.util.HashSet;
import java.util.List;
import java.util.Objects;
import java.util.Set;

/** Immutable canonical collection of independently identified source records. */
public record SanctionsDataset(DatasetIdentity identity, List<ListedEntity> entities) {
    public SanctionsDataset {
        Objects.requireNonNull(identity, "identity");
        entities = List.copyOf(Objects.requireNonNull(entities, "entities"));
        Set<SourceIdentity> seen = new HashSet<>();
        for (ListedEntity entity : entities) {
            Objects.requireNonNull(entity, "entity");
            if (!seen.add(entity.identity())) {
                throw new IllegalArgumentException("duplicate source identity: " + entity.identity());
            }
        }
    }
}
