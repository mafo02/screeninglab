package screeninglab.control.compilation;

import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.domain.sanctions.ListedEntity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.fingerprint.CanonicalSanctionsFingerprint;
import screeninglab.fingerprint.FingerprintWriter;
import screeninglab.normalization.NormalizationMode;
import screeninglab.prepared.CompiledPolicy;
import screeninglab.prepared.CompiledSnapshot;
import screeninglab.prepared.PreparedDataset;
import screeninglab.prepared.PreparedEntity;
import screeninglab.prepared.PreparedName;
import screeninglab.prepared.SnapshotManifest;

/** Sequential, stateless compiler for complete immutable screening snapshots. */
public final class SnapshotCompiler {
    public static final String COMPILER_VERSION = "1";
    public static final int MAX_POLICIES = 16;
    public static final long MAX_PREPARED_NAMES = 2_000_000L;
    private static final Comparator<DatasetIdentity> DATASET_ORDER = Comparator.comparing(DatasetIdentity::datasetId)
            .thenComparing(DatasetIdentity::version);
    private static final Comparator<PolicyReference> POLICY_ORDER = Comparator.comparing(PolicyReference::policyId)
            .thenComparing(PolicyReference::version);

    public CompiledSnapshot compile(SnapshotIdentity identity, List<SanctionsDataset> datasets,
            List<ScreeningProfile> profiles) {
        return compile(identity, datasets, profiles, Runtime.version().toString());
    }

    public CompiledSnapshot compile(SnapshotIdentity identity, List<SanctionsDataset> datasets,
            List<ScreeningProfile> profiles, String javaRuntimeVersion) {
        java.util.Objects.requireNonNull(identity, "identity");
        java.util.Objects.requireNonNull(datasets, "datasets");
        java.util.Objects.requireNonNull(profiles, "profiles");
        java.util.Objects.requireNonNull(javaRuntimeVersion, "javaRuntimeVersion");
        List<String> errors = new ArrayList<>();
        if (profiles.isEmpty()) errors.add("snapshot requires at least one policy");
        if (profiles.size() > MAX_POLICIES) errors.add("policy count exceeds limit " + MAX_POLICIES);
        Map<DatasetIdentity, SanctionsDataset> byId = new HashMap<>();
        for (SanctionsDataset dataset : datasets) {
            if (dataset == null) { errors.add("dataset must not be null"); continue; }
            if (byId.putIfAbsent(dataset.identity(), dataset) != null)
                errors.add("duplicate dataset identity: " + dataset.identity());
            Set<Object> sources = new HashSet<>();
            for (ListedEntity entity : dataset.entities())
                if (!sources.add(entity.identity())) errors.add("duplicate source identity in dataset " + dataset.identity());
        }
        Map<PolicyReference, ScreeningProfile> profileById = new HashMap<>();
        for (ScreeningProfile profile : profiles) {
            if (profile == null) { errors.add("policy must not be null"); continue; }
            if (profileById.putIfAbsent(profile.identity(), profile) != null)
                errors.add("duplicate policy identity: " + profile.identity());
            if (profile.applicableRoles().isEmpty()) errors.add("policy " + profile.identity() + " has no applicable roles");
            if (profile.datasets().isEmpty()) errors.add("policy " + profile.identity() + " has no dataset selections");
            if (profile.strategies().isEmpty()) errors.add("policy " + profile.identity() + " has no matching strategies");
            if (!profile.applicableRoles().containsAll(profile.requiredRoles()))
                errors.add("policy " + profile.identity() + " has required roles outside applicable roles");
            if (!profile.strategies().equals(Set.of(MatchingStrategy.EXACT_NAME)))
                errors.add("policy " + profile.identity() + " uses unsupported matching strategies");
            if (profile.normalizationMode() == null) errors.add("policy " + profile.identity() + " has no normalization mode");
            Set<DatasetIdentity> refs = new HashSet<>();
            Set<Object> selectedSources = new HashSet<>();
            for (DatasetIdentity ref : profile.datasets()) {
                if (!refs.add(ref)) errors.add("policy " + profile.identity() + " has duplicate dataset reference " + ref);
                SanctionsDataset data = byId.get(ref);
                if (data == null) { errors.add("policy " + profile.identity() + " references unresolved dataset " + ref); continue; }
                for (ListedEntity entity : data.entities()) {
                    if (!selectedSources.add(entity.identity()))
                        errors.add("policy " + profile.identity() + " selects overlapping source identity " + entity.identity());
                    if (entity.names().isEmpty()) errors.add("selected record has no usable names: " + entity.identity());
                    else for (IdentityName name : entity.names()) {
                        if (name.value().isBlank()) errors.add("selected record has unusable name: " + entity.identity());
                    }
                }
            }
        }
        if (!errors.isEmpty()) throw new CompilationException(errors);

        Map<PreparedKey, PreparedDataset> preparedByKey = new LinkedHashMap<>();
        Set<PreparedKey> uniqueKeys = new java.util.LinkedHashSet<>();
        long nameCount = 0;
        try {
            for (ScreeningProfile profile : profiles) for (DatasetIdentity ref : profile.datasets()) {
                PreparedKey key = new PreparedKey(ref, profile.normalizationMode());
                if (uniqueKeys.add(key)) {
                    for (ListedEntity entity : byId.get(ref).entities()) nameCount = Math.addExact(nameCount, entity.names().size());
                }
            }
        } catch (ArithmeticException exception) { throw new CompilationException(List.of("prepared name count overflow")); }
        if (nameCount > MAX_PREPARED_NAMES)
            throw new CompilationException(List.of("aggregate prepared-name count exceeds limit " + MAX_PREPARED_NAMES));
        Map<DatasetIdentity, String> canonicalFingerprints = new HashMap<>();
        for (ScreeningProfile profile : profiles) for (DatasetIdentity ref : profile.datasets()) {
            PreparedKey key = new PreparedKey(ref, profile.normalizationMode());
            if (preparedByKey.containsKey(key)) continue;
            SanctionsDataset data = byId.get(ref);
            List<PreparedEntity> entities = new ArrayList<>(data.entities().size());
            for (ListedEntity entity : data.entities()) {
                List<PreparedName> names = new ArrayList<>(entity.names().size());
                for (IdentityName name : entity.names()) names.add(new PreparedName(name,
                        profile.normalizationMode().normalize(name.value())));
                entities.add(new PreparedEntity(entity, names));
            }
            String canonicalFingerprint = canonicalFingerprints.computeIfAbsent(ref,
                    ignored -> CanonicalSanctionsFingerprint.semanticContentFingerprint(data));
            preparedByKey.put(key, new PreparedDataset(ref, profile.normalizationMode(),
                    profile.normalizationMode().version(), canonicalFingerprint, entities));
        }
        List<ScreeningProfile> orderedProfiles = profiles.stream().sorted(Comparator.comparing(ScreeningProfile::identity, POLICY_ORDER)).toList();
        Map<PolicyReference, CompiledPolicy> compiledPolicies = new LinkedHashMap<>();
        List<SnapshotManifest.PolicyFingerprint> policyManifest = new ArrayList<>();
        for (ScreeningProfile profile : orderedProfiles) {
            List<PreparedDataset> selected = profile.datasets().stream()
                    .map(id -> preparedByKey.get(new PreparedKey(id, profile.normalizationMode()))).toList();
            String fp = policyFingerprint(profile, selected);
            CompiledPolicy compiled = new CompiledPolicy(profile.identity(), profile.applicableRoles(), profile.requiredRoles(),
                    selected, profile.strategies(), profile.normalizationMode(), fp);
            compiledPolicies.put(profile.identity(), compiled);
            policyManifest.add(new SnapshotManifest.PolicyFingerprint(profile.identity().policyId(), profile.identity().version(), fp,
                    profile.strategies().stream().map(Enum::name).sorted().toList(), MatchingStrategy.EXACT_NAME.version(),
                    profile.normalizationMode().name(), profile.normalizationMode().version()));
        }
        List<PreparedDataset> prepared = preparedByKey.entrySet().stream()
                .sorted(Comparator.comparing((Map.Entry<PreparedKey, PreparedDataset> e) -> e.getKey().identity, DATASET_ORDER)
                        .thenComparing(e -> e.getKey().mode.name()))
                .map(Map.Entry::getValue).toList();
        List<SnapshotManifest.DatasetFingerprint> datasetManifest = prepared.stream().map(d ->
                new SnapshotManifest.DatasetFingerprint(d.identity().datasetId(), d.identity().version(), d.contentFingerprint(),
                        d.normalizationMode().identifier(), d.normalizationVersion())).toList();
        String semanticFp = semanticFingerprint(datasetManifest, policyManifest, prepared);
        SnapshotManifest manifest = new SnapshotManifest(identity, semanticFp, datasetManifest, policyManifest,
                COMPILER_VERSION, javaRuntimeVersion);
        return new CompiledSnapshot(manifest, prepared, compiledPolicies, nameCount);
    }

    private static String policyFingerprint(ScreeningProfile p, List<PreparedDataset> datasets) {
        FingerprintWriter w = new FingerprintWriter().putString("screeninglab-policy-v1")
                .putString(p.identity().policyId()).putString(p.identity().version());
        w.putInt(p.applicableRoles().size());
        p.applicableRoles().stream().map(r -> r.value()).sorted().forEach(w::putString);
        w.putInt(p.requiredRoles().size()); p.requiredRoles().stream().map(r -> r.value()).sorted().forEach(w::putString);
        w.putInt(datasets.size());
        for (PreparedDataset d : datasets) w.putString(d.identity().datasetId()).putString(d.identity().version());
        w.putInt(p.strategies().size());
        p.strategies().stream().sorted().forEach(s -> w.putString(s.name()).putString(s.version()));
        return w.putString(p.normalizationMode().identifier()).putString(p.normalizationMode().version()).finishHex();
    }

    private static String semanticFingerprint(List<SnapshotManifest.DatasetFingerprint> datasets,
            List<SnapshotManifest.PolicyFingerprint> policies, List<PreparedDataset> prepared) {
        FingerprintWriter w = new FingerprintWriter().putString("screeninglab-compiled-snapshot-semantics-v1")
                .putInt(datasets.size());
        for (SnapshotManifest.DatasetFingerprint d : datasets) w.putString(d.datasetId()).putString(d.version())
                .putString(d.contentFingerprint()).putString(d.normalizationMode()).putString(d.normalizationVersion());
        w.putInt(policies.size());
        for (SnapshotManifest.PolicyFingerprint p : policies) w.putString(p.policyId()).putString(p.version()).putString(p.contentFingerprint());
        for (PreparedDataset d : prepared) {
            w.putInt(d.entities().size());
            for (PreparedEntity entity : d.entities()) {
                w.putInt(entity.names().size());
                for (PreparedName n : entity.names()) w.putString(n.comparisonValue());
            }
        }
        return w.finishHex();
    }
    private record PreparedKey(DatasetIdentity identity, NormalizationMode mode) { }
}
