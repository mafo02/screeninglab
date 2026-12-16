package screeninglab.lab.session;

import java.util.Objects;
import screeninglab.lab.synthetic.population.NameVocabulary;
import screeninglab.lab.synthetic.population.SyntheticPopulation;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsDataset;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsGenerator;
import screeninglab.lab.workload.SyntheticWorkload;

/** Single-threaded, explicit laboratory state. Generated values publish only after successful creation. */
public final class LaboratorySession {
    private LaboratoryConfiguration configuration;
    private SyntheticPopulation population;
    private SyntheticSanctionsDataset dataset;
    private SyntheticWorkload workload;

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
    public boolean datasetReady() { return dataset != null; }
    public boolean workloadReady() { return workload != null; }

    public void setConfiguration(LaboratoryConfiguration next) {
        Objects.requireNonNull(next, "next");
        boolean populationChanged = !configuration.population().equals(next.population())
                || !configuration.vocabularyVersion().equals(next.vocabularyVersion());
        boolean datasetChanged = populationChanged || !configuration.dataset().equals(next.dataset());
        boolean workloadChanged = datasetChanged || !configuration.workload().equals(next.workload());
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
    }

    public void reset() {
        setConfiguration(LaboratoryConfiguration.defaults());
    }

    public SyntheticSanctionsDataset generateDataset() {
        SyntheticSanctionsDataset generated = new SyntheticSanctionsGenerator()
                .generate(configuration.dataset(), population);
        dataset = generated;
        workload = null;
        return generated;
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

    public SyntheticSanctionsDataset requireDataset() {
        if (dataset == null) {
            throw new IllegalStateException("no active dataset; run 'dataset generate' first");
        }
        return dataset;
    }

    private static SyntheticPopulation createPopulation(LaboratoryConfiguration configuration) {
        return new SyntheticPopulation(configuration.population(), NameVocabulary.loadBundled());
    }
}
