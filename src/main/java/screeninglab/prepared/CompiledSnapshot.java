package screeninglab.prepared;

import java.util.List;
import java.util.Map;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.Objects;
import screeninglab.domain.input.PolicyReference;

/** Complete immutable prepared state with exact versioned policy lookup. */
public record CompiledSnapshot(SnapshotManifest manifest, List<PreparedDataset> datasets,
        Map<PolicyReference, CompiledPolicy> policies, long preparedNameCount) {
    public CompiledSnapshot {
        Objects.requireNonNull(manifest, "manifest");
        datasets = List.copyOf(Objects.requireNonNull(datasets, "datasets"));
        policies = Collections.unmodifiableMap(new LinkedHashMap<>(Objects.requireNonNull(policies, "policies")));
        if (preparedNameCount < 0) throw new IllegalArgumentException("preparedNameCount must be non-negative");
    }
    public CompiledPolicy policy(PolicyReference identity) {
        CompiledPolicy result = policies.get(identity);
        if (result == null) throw new IllegalArgumentException("unknown policy: " + identity);
        return result;
    }
}
