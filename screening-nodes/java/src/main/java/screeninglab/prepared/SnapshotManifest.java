package screeninglab.prepared;

import java.util.List;
import java.util.Objects;
import screeninglab.domain.snapshot.SnapshotIdentity;

/** Semantic and operational provenance for one compiled snapshot. */
public record SnapshotManifest(SnapshotIdentity identity, String semanticFingerprint,
        List<DatasetFingerprint> datasets, List<PolicyFingerprint> policies,
        String compilerVersion, String javaRuntimeVersion) {
    public SnapshotManifest {
        Objects.requireNonNull(identity, "identity");
        Objects.requireNonNull(semanticFingerprint, "semanticFingerprint");
        datasets = List.copyOf(Objects.requireNonNull(datasets, "datasets"));
        policies = List.copyOf(Objects.requireNonNull(policies, "policies"));
        Objects.requireNonNull(compilerVersion, "compilerVersion");
        Objects.requireNonNull(javaRuntimeVersion, "javaRuntimeVersion");
    }
    public record DatasetFingerprint(String datasetId, String version, String contentFingerprint,
            String normalizationMode, String normalizationVersion) { }
    public record PolicyFingerprint(String policyId, String version, String contentFingerprint,
            List<String> matchingStrategies, String matchingSemanticsVersion,
            String normalizationMode, String normalizationVersion) {
        public PolicyFingerprint { matchingStrategies = List.copyOf(matchingStrategies); }
    }
}
