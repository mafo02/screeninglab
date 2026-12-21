package screeninglab.domain.sanctions;

import screeninglab.domain.identity.AttributeProvenance;

/** Stable logical identity and version for canonical sanctions data. */
public record DatasetIdentity(String datasetId, String version) {
    public DatasetIdentity {
        datasetId = AttributeProvenance.requireText(datasetId, "datasetId");
        version = AttributeProvenance.requireText(version, "version");
    }
}
