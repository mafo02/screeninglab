package screeninglab.lab.fixtures;

import java.io.BufferedWriter;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.AtomicMoveNotSupportedException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.TreeMap;
import java.util.function.LongFunction;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.lab.execution.RunAbortedException;
import screeninglab.lab.execution.SequentialExecutionHarness;
import screeninglab.lab.workload.GeneratedRequest;
import screeninglab.lab.workload.SyntheticWorkload;
import screeninglab.prepared.CompiledPolicy;
import screeninglab.prepared.CompiledSnapshot;
import screeninglab.prepared.PreparedDataset;
import screeninglab.screening.ScreeningEngine;

/** Publishes a portable fixture directory only after every payload and its manifest are complete. */
public final class PortableFixtureExporter {
    private final SequentialExecutionHarness harness;

    public PortableFixtureExporter() { this(new SequentialExecutionHarness()); }
    public PortableFixtureExporter(SequentialExecutionHarness harness) { this.harness = harness; }

    public void export(Path destination, ScreeningEngine engine, CompiledSnapshot snapshot,
            SyntheticWorkload workload, long start, long count) throws IOException {
        Path target = destination.toAbsolutePath().normalize();
        if (Files.exists(target)) throw new IllegalArgumentException("fixture destination already exists: " + target);
        Path parent = target.getParent();
        if (parent == null || !Files.isDirectory(parent)) throw new IllegalArgumentException("fixture destination parent directory does not exist: " + parent);
        validateUnicode(snapshot);
        Path temporary = Files.createTempDirectory(parent, "." + target.getFileName() + ".tmp-");
        try {
            List<SanctionsDataset> datasets = canonicalDatasets(snapshot);
            List<ScreeningProfile> policies = profiles(snapshot);
            Files.writeString(temporary.resolve(PortableFixtureCodec.DATASETS_FILE),
                    FixtureJson.write(PortableFixtureCodec.datasetsPayload(datasets)) + "\n", StandardCharsets.UTF_8);
            Files.writeString(temporary.resolve(PortableFixtureCodec.POLICIES_FILE),
                    FixtureJson.write(PortableFixtureCodec.policiesPayload(policies)) + "\n", StandardCharsets.UTF_8);
            Path cases = temporary.resolve(PortableFixtureCodec.CASES_FILE);
            try (BufferedWriter writer = Files.newBufferedWriter(cases, StandardCharsets.UTF_8)) {
                screeninglab.lab.execution.OutcomeSink sink = (ordinal, outcome) -> {
                    GeneratedRequest generated = workload.requestAt(ordinal);
                    Map<String, Object> row = PortableFixtureCodec.caseRow(ordinal, generated.request(), outcome,
                            generated.truth(), "reference-generated");
                    writer.write(FixtureJson.write(row));
                    writer.write('\n');
                };
                try { harness.execute(engine, snapshot, workload, start, count, sink); }
                catch (RunAbortedException exception) {
                    if (exception.getCause() instanceof IOException io) throw io;
                    throw new IOException(exception.getMessage(), exception);
                }
            }
            Map<String, Object> hashes = new LinkedHashMap<>();
            hashes.put(PortableFixtureCodec.DATASETS_FILE, PortableFixtureCodec.sha256(temporary.resolve(PortableFixtureCodec.DATASETS_FILE)));
            hashes.put(PortableFixtureCodec.POLICIES_FILE, PortableFixtureCodec.sha256(temporary.resolve(PortableFixtureCodec.POLICIES_FILE)));
            hashes.put(PortableFixtureCodec.CASES_FILE, PortableFixtureCodec.sha256(cases));
            Map<String, Object> manifest = PortableFixtureCodec.map("schemaVersion", PortableFixtureCodec.SCHEMA,
                    "producer", PortableFixtureCodec.map("name", "ScreeningLab", "version", "0.1.0-SNAPSHOT",
                            "runtime", Runtime.version().toString()),
                    "datasetCount", datasets.size(), "policyCount", policies.size(), "caseCount", count,
                    "ordinalRange", PortableFixtureCodec.map("start", start, "count", count),
                    "workloadConfigurationFingerprint", workload.configurationFingerprint(),
                    "snapshot", PortableFixtureCodec.map("id", snapshot.manifest().identity().snapshotId(),
                            "version", snapshot.manifest().identity().version(),
                            "semanticFingerprint", snapshot.manifest().semanticFingerprint()),
                    "payloadSha256", hashes);
            Files.writeString(temporary.resolve("manifest.json"), FixtureJson.write(manifest) + "\n", StandardCharsets.UTF_8);
            try { Files.move(temporary, target, StandardCopyOption.ATOMIC_MOVE); }
            catch (AtomicMoveNotSupportedException exception) { Files.move(temporary, target); }
        } catch (IOException | RuntimeException exception) {
            removeTemporary(temporary);
            throw exception;
        }
    }

    /** Writes cases supplied by an independent oracle or an authored fixture recipe. */
    public void exportCases(Path destination, CompiledSnapshot snapshot, long start, long count,
            LongFunction<PortableFixtureCase> caseAt) throws IOException {
        exportCases(destination, snapshot, start, count, null, caseAt);
    }

    /** Writes cases and optional generator configuration provenance in the existing M1.5 manifest. */
    public void exportCases(Path destination, CompiledSnapshot snapshot, long start, long count,
            String workloadConfigurationFingerprint, LongFunction<PortableFixtureCase> caseAt) throws IOException {
        if (start < 0 || count <= 0) throw new IllegalArgumentException("fixture range must be nonnegative and nonempty");
        long end = Math.addExact(start, count);
        if (end > screeninglab.lab.session.LaboratoryConfiguration.MAX_WORKLOAD_REQUESTS)
            throw new IllegalArgumentException("fixture range exceeds the supported case limit");
        if (snapshot == null || caseAt == null) throw new NullPointerException("snapshot and caseAt are required");
        Path target = destination.toAbsolutePath().normalize();
        if (Files.exists(target)) throw new IllegalArgumentException("fixture destination already exists: " + target);
        Path parent = target.getParent();
        if (parent == null || !Files.isDirectory(parent))
            throw new IllegalArgumentException("fixture destination parent directory does not exist: " + parent);
        List<SanctionsDataset> datasets = canonicalDatasets(snapshot);
        validateUnicode(snapshot);
        List<ScreeningProfile> policies = profiles(snapshot);
        Path temporary = Files.createTempDirectory(parent, "." + target.getFileName() + ".tmp-");
        try {
            Files.writeString(temporary.resolve(PortableFixtureCodec.DATASETS_FILE),
                    FixtureJson.write(PortableFixtureCodec.datasetsPayload(datasets)) + "\n", StandardCharsets.UTF_8);
            Files.writeString(temporary.resolve(PortableFixtureCodec.POLICIES_FILE),
                    FixtureJson.write(PortableFixtureCodec.policiesPayload(policies)) + "\n", StandardCharsets.UTF_8);
            Path cases = temporary.resolve(PortableFixtureCodec.CASES_FILE);
            try (BufferedWriter writer = Files.newBufferedWriter(cases, StandardCharsets.UTF_8)) {
                for (long ordinal = start; ordinal < end; ordinal++) {
                    PortableFixtureCase row = java.util.Objects.requireNonNull(caseAt.apply(ordinal), "fixture case");
                    if (row.ordinal() != ordinal) throw new IllegalArgumentException("fixture source returned a noncontiguous ordinal");
                    writer.write(FixtureJson.write(PortableFixtureCodec.caseRow(ordinal, row.request(),
                            row.expectedOutcome(), row.identityTruth(), row.expectedOutcomeOrigin())));
                    writer.write('\n');
                }
            }
            Map<String, Object> hashes = new LinkedHashMap<>();
            hashes.put(PortableFixtureCodec.DATASETS_FILE, PortableFixtureCodec.sha256(temporary.resolve(PortableFixtureCodec.DATASETS_FILE)));
            hashes.put(PortableFixtureCodec.POLICIES_FILE, PortableFixtureCodec.sha256(temporary.resolve(PortableFixtureCodec.POLICIES_FILE)));
            hashes.put(PortableFixtureCodec.CASES_FILE, PortableFixtureCodec.sha256(cases));
            Map<String, Object> manifest = PortableFixtureCodec.map("schemaVersion", PortableFixtureCodec.SCHEMA,
                    "producer", PortableFixtureCodec.map("name", "ScreeningLab benchmark fixture materializer",
                            "version", "1", "runtime", Runtime.version().toString()),
                    "datasetCount", datasets.size(), "policyCount", policies.size(), "caseCount", count,
                    "ordinalRange", PortableFixtureCodec.map("start", start, "count", count),
                    "snapshot", PortableFixtureCodec.map("id", snapshot.manifest().identity().snapshotId(),
                            "version", snapshot.manifest().identity().version(),
                            "semanticFingerprint", snapshot.manifest().semanticFingerprint()),
                    "payloadSha256", hashes);
            if (workloadConfigurationFingerprint != null)
                manifest.put("workloadConfigurationFingerprint", workloadConfigurationFingerprint);
            Files.writeString(temporary.resolve("manifest.json"), FixtureJson.write(manifest) + "\n", StandardCharsets.UTF_8);
            try { Files.move(temporary, target, StandardCopyOption.ATOMIC_MOVE); }
            catch (AtomicMoveNotSupportedException exception) { Files.move(temporary, target); }
        } catch (IOException | RuntimeException exception) {
            removeTemporary(temporary);
            throw exception;
        }
    }

    private static List<SanctionsDataset> canonicalDatasets(CompiledSnapshot snapshot) {
        Map<DatasetIdentity, SanctionsDataset> values = new TreeMap<>(Comparator.comparing(DatasetIdentity::datasetId)
                .thenComparing(DatasetIdentity::version));
        for (PreparedDataset prepared : snapshot.datasets()) {
            SanctionsDataset canonical = new SanctionsDataset(prepared.identity(),
                    prepared.entities().stream().map(e -> e.original()).toList());
            SanctionsDataset previous = values.putIfAbsent(canonical.identity(), canonical);
            if (previous != null && !previous.equals(canonical))
                throw new IllegalArgumentException("snapshot contains inconsistent canonical datasets for " + canonical.identity());
        }
        return List.copyOf(values.values());
    }

    private static List<ScreeningProfile> profiles(CompiledSnapshot snapshot) {
        List<ScreeningProfile> result = new ArrayList<>();
        for (CompiledPolicy policy : snapshot.policies().values()) result.add(new ScreeningProfile(policy.identity(),
                policy.applicableRoles(), policy.requiredRoles(), policy.datasets().stream().map(PreparedDataset::identity).toList(),
                policy.strategies(), policy.normalizationMode()));
        return List.copyOf(result);
    }

    private static void validateUnicode(CompiledSnapshot snapshot) {
        for (SanctionsDataset dataset : canonicalDatasets(snapshot)) {
            for (var entity : dataset.entities()) {
                scalar(entity.identity().authority()); scalar(entity.identity().source()); scalar(entity.identity().recordId());
                for (var name : entity.names()) {
                    scalar(name.value()); scalar(name.provenance().source()); scalar(name.provenance().recordReference());
                    scalar(name.provenance().attributeReference());
                }
                for (var designation : entity.designations()) { scalar(designation.programme()); scalar(designation.value()); }
            }
        }
    }

    private static void scalar(String value) { FixtureJson.requireScalars(value, "canonical dataset value"); }

    private static void removeTemporary(Path directory) {
        if (!Files.exists(directory)) return;
        try (var paths = Files.walk(directory)) {
            for (Path path : paths.sorted(Comparator.reverseOrder()).toList()) Files.deleteIfExists(path);
        } catch (IOException ignored) { }
    }
}
