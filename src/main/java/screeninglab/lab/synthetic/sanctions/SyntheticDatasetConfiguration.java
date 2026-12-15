package screeninglab.lab.synthetic.sanctions;

import java.util.Objects;
import screeninglab.domain.sanctions.DatasetIdentity;

/** Exact two-source dataset shape; source names are stable independently of identity ordinals. */
public record SyntheticDatasetConfiguration(
        DatasetIdentity identity,
        String authority,
        String sourceA,
        String sourceB,
        int sourceARecordCount,
        int sourceBRecordCount,
        int aliasesPerRecord,
        int overlapCount,
        long seed,
        String generatorVersion) {
    public SyntheticDatasetConfiguration {
        Objects.requireNonNull(identity, "identity");
        requireText(authority, "authority");
        requireText(sourceA, "sourceA");
        requireText(sourceB, "sourceB");
        requireText(generatorVersion, "generatorVersion");
        if (sourceA.equals(sourceB)) {
            throw new IllegalArgumentException("sourceA and sourceB must have different identifiers");
        }
        if (sourceARecordCount < 0 || sourceBRecordCount < 0 || aliasesPerRecord < 0 || overlapCount < 0) {
            throw new IllegalArgumentException("record, alias and overlap counts must not be negative");
        }
        Math.addExact(aliasesPerRecord, 1);
        if (overlapCount > sourceARecordCount || overlapCount > sourceBRecordCount) {
            throw new IllegalArgumentException("overlap cannot exceed either source record count");
        }
        Math.addExact(sourceARecordCount, sourceBRecordCount);
    }

    public int recordCount() {
        return Math.addExact(sourceARecordCount, sourceBRecordCount);
    }

    public long distinctIdentityCount() {
        return (long) sourceARecordCount + sourceBRecordCount - overlapCount;
    }

    private static void requireText(String value, String name) {
        Objects.requireNonNull(value, name);
        if (value.isBlank()) {
            throw new IllegalArgumentException(name + " must not be blank");
        }
    }
}
