package screeninglab.fingerprint;

import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.sanctions.Designation;
import screeninglab.domain.sanctions.ListedEntity;
import screeninglab.domain.sanctions.SanctionsDataset;

/** Canonical dataset encodings shared by the laboratory and compilation control plane. */
public final class CanonicalSanctionsFingerprint {
    private CanonicalSanctionsFingerprint() { }

    /** M1.2 encoding retained byte-for-byte; excludes logical dataset identity. */
    public static String contentFingerprint(SanctionsDataset dataset) {
        FingerprintWriter writer = new FingerprintWriter().putString("screeninglab-canonical-sanctions-content-v1")
                .putInt(dataset.entities().size());
        for (ListedEntity entity : dataset.entities()) {
            writer.putString(entity.identity().authority()).putString(entity.identity().source())
                    .putString(entity.identity().recordId()).putInt(entity.names().size());
            for (IdentityName name : entity.names()) writer.putString(name.value())
                    .putString(name.provenance().source()).putString(name.provenance().recordReference())
                    .putString(name.provenance().attributeReference());
            writer.putInt(entity.designations().size());
            for (Designation designation : entity.designations())
                writer.putString(designation.programme()).putString(designation.value());
        }
        return writer.finishHex();
    }

    /** Snapshot semantic encoding also binds the canonical content to its logical identity. */
    public static String semanticContentFingerprint(SanctionsDataset dataset) {
        return new FingerprintWriter().putString("screeninglab-canonical-sanctions-semantic-v1")
                .putString(dataset.identity().datasetId()).putString(dataset.identity().version())
                .putString(contentFingerprint(dataset)).finishHex();
    }
}
