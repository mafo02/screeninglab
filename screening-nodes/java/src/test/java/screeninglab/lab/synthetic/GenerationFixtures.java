package screeninglab.lab.synthetic;

import java.time.Instant;
import java.util.EnumMap;
import java.util.Map;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.input.ScreeningPurpose;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.lab.synthetic.population.NameVocabulary;
import screeninglab.lab.synthetic.population.PopulationConfiguration;
import screeninglab.lab.synthetic.population.SyntheticPopulation;
import screeninglab.lab.synthetic.sanctions.SyntheticDatasetConfiguration;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsDataset;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsGenerator;
import screeninglab.lab.workload.RequestProfile;
import screeninglab.lab.workload.Scenario;
import screeninglab.lab.workload.SyntheticWorkload;
import screeninglab.lab.workload.SyntheticWorkloadConfiguration;

public final class GenerationFixtures {
    private GenerationFixtures() {
    }

    public static SyntheticPopulation population() {
        return population(2, 42);
    }

    public static SyntheticPopulation population(int aliases, long seed) {
        return new SyntheticPopulation(new PopulationConfiguration(
                "test-population", 35, 25, aliases, seed, SyntheticPopulation.GENERATOR_VERSION),
                NameVocabulary.loadBundled());
    }

    public static SyntheticDatasetConfiguration datasetConfiguration(int overlap) {
        return new SyntheticDatasetConfiguration(new DatasetIdentity("test-dataset", "1"),
                "test-authority", "source-a", "source-b", 8, 7, 2, overlap, 7,
                SyntheticSanctionsGenerator.GENERATOR_VERSION);
    }

    public static SyntheticSanctionsDataset dataset(int overlap) {
        return new SyntheticSanctionsGenerator().generate(datasetConfiguration(overlap), population());
    }

    public static SyntheticWorkload workload() {
        EnumMap<Scenario, Integer> counts = new EnumMap<>(Scenario.class);
        for (Scenario scenario : Scenario.values()) {
            counts.put(scenario, 1);
        }
        return workload(new SyntheticWorkloadConfiguration("test-workload", 8, 31415,
                SyntheticWorkload.GENERATOR_VERSION, RequestProfile.COMPLEX,
                new PolicyReference("test-policy", "1"), ScreeningPurpose.INITIATION,
                Instant.parse("2026-12-15T12:00:00Z"), 100, counts));
    }

    public static SyntheticWorkload workload(SyntheticWorkloadConfiguration configuration) {
        SyntheticPopulation population = population();
        SyntheticSanctionsDataset dataset = new SyntheticSanctionsGenerator().generate(
                datasetConfiguration(3), population);
        return new SyntheticWorkload(configuration, population, dataset);
    }

    public static Map<Scenario, Integer> scenarioCounts(Scenario scenario, int count) {
        EnumMap<Scenario, Integer> result = new EnumMap<>(Scenario.class);
        for (Scenario value : Scenario.values()) {
            result.put(value, value == scenario ? count : 0);
        }
        return Map.copyOf(result);
    }
}
