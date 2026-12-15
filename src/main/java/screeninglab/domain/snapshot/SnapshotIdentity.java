package screeninglab.domain.snapshot;

import screeninglab.domain.identity.AttributeProvenance;

/** Logical identity and version used to attribute a screening evaluation. */
public record SnapshotIdentity(String snapshotId, String version) {
    public SnapshotIdentity {
        snapshotId = AttributeProvenance.requireText(snapshotId, "snapshotId");
        version = AttributeProvenance.requireText(version, "version");
    }
}
