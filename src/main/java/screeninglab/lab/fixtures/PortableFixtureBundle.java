package screeninglab.lab.fixtures;

import java.nio.file.Path;
import java.util.List;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.domain.policy.ScreeningProfile;

/** Validated manifest and canonical source payloads; case rows remain on disk for bounded streaming. */
public record PortableFixtureBundle(Path directory, SnapshotIdentity snapshot, String semanticFingerprint,
        String workloadConfigurationFingerprint, long startOrdinal, long caseCount,
        List<SanctionsDataset> datasets, List<ScreeningProfile> policies, Path casesFile) {
    public PortableFixtureBundle {
        datasets = List.copyOf(datasets);
        policies = List.copyOf(policies);
    }
}
