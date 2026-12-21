package screeninglab.prepared;

import java.util.List;
import java.util.Objects;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.normalization.NormalizationMode;

/** Dataset prepared for one explicit normalization mode. */
public record PreparedDataset(DatasetIdentity identity, NormalizationMode normalizationMode,
        String normalizationVersion, String contentFingerprint, List<PreparedEntity> entities) {
    public PreparedDataset {
        Objects.requireNonNull(identity, "identity");
        Objects.requireNonNull(normalizationMode, "normalizationMode");
        Objects.requireNonNull(normalizationVersion, "normalizationVersion");
        Objects.requireNonNull(contentFingerprint, "contentFingerprint");
        entities = List.copyOf(Objects.requireNonNull(entities, "entities"));
    }
}
