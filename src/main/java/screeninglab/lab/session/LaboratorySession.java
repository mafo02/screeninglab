package screeninglab.lab.session;

import java.util.Objects;
import screeninglab.lab.synthetic.population.NameVocabulary;
import screeninglab.lab.synthetic.population.SyntheticPopulation;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsDataset;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsGenerator;
import screeninglab.lab.workload.SyntheticWorkload;
import screeninglab.control.compilation.SnapshotCompiler;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.fingerprint.CanonicalSanctionsFingerprint;
import screeninglab.fingerprint.FingerprintWriter;
import screeninglab.prepared.CompiledSnapshot;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.screening.reference.ReferenceScreeningEngine;

/** Single-threaded, explicit laboratory state. Generated values publish only after successful creation. */
public final class LaboratorySession {
    private LaboratoryConfiguration configuration;
    private SyntheticPopulation population;
    private SyntheticSanctionsDataset dataset;
    private SyntheticWorkload workload;
    private CompiledSnapshot snapshot;
    private ReferenceScreeningEngine engine;

    public LaboratorySession() {
        this(LaboratoryConfiguration.defaults());
    }

    public LaboratorySession(LaboratoryConfiguration configuration) {
        this.configuration = Objects.requireNonNull(configuration, "configuration");
        this.population = createPopulation(configuration);
    }

    public LaboratoryConfiguration configuration() { return configuration; }
    public SyntheticPopulation population() { return population; }
    public SyntheticSanctionsDataset dataset() { return dataset; }
    public SyntheticWorkload workload() { return workload; }
    public CompiledSnapshot snapshot() { return snapshot; }
    public ReferenceScreeningEngine engine() { return engine; }
    public boolean snapshotReady() { return snapshot != null; }
    public boolean engineReady() { return engine != null; }
    public boolean datasetReady() { return dataset != null; }
    public boolean workloadReady() { return workload != null; }

    public void setConfiguration(LaboratoryConfiguration next) {
        Objects.requireNonNull(next, "next");
        boolean populationChanged = !configuration.population().equals(next.population())
                || !configuration.vocabularyVersion().equals(next.vocabularyVersion());
        boolean datasetChanged = populationChanged || !configuration.dataset().equals(next.dataset());
        boolean workloadChanged = datasetChanged || !configuration.workload().equals(next.workload());
        boolean snapshotChanged = datasetChanged || !configuration.policies().equals(next.policies())
                || !configuration.snapshotId().equals(next.snapshotId());
        SyntheticPopulation nextPopulation = populationChanged ? createPopulation(next) : population;
        if (!datasetChanged && workloadChanged && dataset != null) {
            new SyntheticWorkload(next.workload(), nextPopulation, dataset);
        }
        configuration = next;
        population = nextPopulation;
        if (datasetChanged) {
            dataset = null;
        }
        if (workloadChanged) {
            workload = null;
        }
        if (snapshotChanged) {
            snapshot = null;
            engine = null;
        }
    }

    public void reset() {
        setConfiguration(LaboratoryConfiguration.defaults());
    }

    public SyntheticSanctionsDataset generateDataset() {
        SyntheticSanctionsDataset generated = new SyntheticSanctionsGenerator()
                .generate(configuration.dataset(), population);
        dataset = generated;
        workload = null;
        snapshot = null;
        engine = null;
        return generated;
    }

    public CompiledSnapshot compileSnapshot() {
        if (dataset == null) throw new IllegalStateException("no active dataset; run 'dataset generate' first");
        SnapshotCompiler compiler = new SnapshotCompiler();
        String version = contentVersion(dataset.canonicalDataset(), configuration.policies(), Runtime.version().toString());
        CompiledSnapshot compiled = compiler.compile(new SnapshotIdentity(configuration.snapshotId(), version),
                java.util.List.of(dataset.canonicalDataset()), configuration.policies(), Runtime.version().toString());
        snapshot = compiled;
        engine = null;
        return compiled;
    }

    public ReferenceScreeningEngine prepareEngine() {
        if (snapshot == null) throw new IllegalStateException("no compiled snapshot; run 'snapshot compile' first");
        ReferenceScreeningEngine prepared = new ReferenceScreeningEngine(snapshot);
        engine = prepared;
        return prepared;
    }

    public CompiledSnapshot validatePolicies() {
        if (dataset == null) throw new IllegalStateException("no active dataset; run 'dataset generate' first");
        String version = contentVersion(dataset.canonicalDataset(), configuration.policies(), Runtime.version().toString());
        return new SnapshotCompiler().compile(new SnapshotIdentity(configuration.snapshotId(), version),
                java.util.List.of(dataset.canonicalDataset()), configuration.policies(), Runtime.version().toString());
    }

    public SyntheticWorkload prepareWorkload() {
        if (dataset == null) {
            throw new IllegalStateException("no active dataset; run 'dataset generate' first");
        }
        SyntheticWorkload prepared = new SyntheticWorkload(configuration.workload(), population, dataset);
        workload = prepared;
        return prepared;
    }

    public SyntheticWorkload requireWorkload() {
        if (workload == null) {
            throw new IllegalStateException("no prepared workload; run 'workload prepare' first");
        }
        return workload;
    }

    public ReferenceScreeningEngine requireEngine() {
        if (engine == null) throw new IllegalStateException("no prepared engine; run 'engine prepare' first");
        return engine;
    }

    public SyntheticSanctionsDataset requireDataset() {
        if (dataset == null) {
            throw new IllegalStateException("no active dataset; run 'dataset generate' first");
        }
        return dataset;
    }

    private static SyntheticPopulation createPopulation(LaboratoryConfiguration configuration) {
        return new SyntheticPopulation(configuration.population(), NameVocabulary.loadBundled());
    }

    private static String contentVersion(screeninglab.domain.sanctions.SanctionsDataset dataset,
            java.util.List<ScreeningProfile> policies, String runtimeVersion) {
        FingerprintWriter writer = new FingerprintWriter().putString("screeninglab-laboratory-snapshot-version-v1")
                .putString(CanonicalSanctionsFingerprint.semanticContentFingerprint(dataset)).putString(runtimeVersion);
        java.util.List<ScreeningProfile> ordered = policies.stream()
                .sorted(java.util.Comparator.comparing((ScreeningProfile p) -> p.identity().policyId())
                        .thenComparing(p -> p.identity().version())).toList();
        writer.putInt(ordered.size());
        for (ScreeningProfile p : ordered) {
            writer.putString(p.identity().policyId()).putString(p.identity().version())
                    .putString(p.normalizationMode().name()).putString(p.normalizationMode().version());
            writer.putInt(p.applicableRoles().size());
            p.applicableRoles().stream().map(r -> r.value()).sorted().forEach(writer::putString);
            writer.putInt(p.requiredRoles().size());
            p.requiredRoles().stream().map(r -> r.value()).sorted().forEach(writer::putString);
            writer.putInt(p.datasets().size());
            p.datasets().forEach(d -> writer.putString(d.datasetId()).putString(d.version()));
            writer.putInt(p.strategies().size());
            p.strategies().stream().sorted().forEach(s -> writer.putString(s.name()).putString(s.version()));
        }
        return writer.finishHex();
    }
}
