package screeninglab.lab.session;

import java.io.BufferedReader;
import java.io.BufferedWriter;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardOpenOption;
import java.time.Instant;
import java.util.Collections;
import java.util.EnumMap;
import java.util.Locale;
import java.util.Map;
import java.util.Properties;
import java.util.Set;
import java.util.TreeMap;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.input.ScreeningPurpose;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.lab.synthetic.population.PopulationConfiguration;
import screeninglab.lab.synthetic.sanctions.SyntheticDatasetConfiguration;
import screeninglab.lab.workload.RequestProfile;
import screeninglab.lab.workload.Scenario;
import screeninglab.lab.workload.SyntheticWorkloadConfiguration;

/** Versioned UTF-8 properties persistence for reproducible generation settings. */
public final class LaboratoryConfigFile {
    private static final String SCHEMA = "schema.version";
    public static final long MAX_CONFIG_BYTES = 65_536;

    private LaboratoryConfigFile() {
    }

    public static LaboratoryConfiguration read(Path path) throws IOException {
        if (Files.size(path) > MAX_CONFIG_BYTES) {
            throw new IllegalArgumentException("configuration file exceeds " + MAX_CONFIG_BYTES + " bytes");
        }
        Properties properties = new Properties();
        try (BufferedReader reader = Files.newBufferedReader(path, StandardCharsets.UTF_8)) {
            properties.load(reader);
        }
        Set<String> allowed = allowedKeys();
        for (String key : properties.stringPropertyNames()) {
            if (!allowed.contains(key)) {
                throw new IllegalArgumentException("unknown configuration key: " + key);
            }
        }
        String version = required(properties, SCHEMA);
        if (!LaboratoryConfiguration.SCHEMA_VERSION.equals(version)) {
            throw new IllegalArgumentException("unsupported configuration schema version: " + version);
        }
        String vocabulary = required(properties, "vocabulary.version");
        PopulationConfiguration population = new PopulationConfiguration(
                required(properties, "population.id"), integer(properties, "population.people"),
                integer(properties, "population.organisations"), integer(properties, "population.aliases"),
                longValue(properties, "population.seed"), required(properties, "population.generator-version"));
        SyntheticDatasetConfiguration dataset = new SyntheticDatasetConfiguration(
                new DatasetIdentity(required(properties, "dataset.id"), required(properties, "dataset.version")),
                required(properties, "dataset.authority"), required(properties, "dataset.source-a"),
                required(properties, "dataset.source-b"), integer(properties, "dataset.source-a-records"),
                integer(properties, "dataset.source-b-records"), integer(properties, "dataset.aliases"),
                integer(properties, "dataset.overlap"), longValue(properties, "dataset.seed"),
                required(properties, "dataset.generator-version"));
        EnumMap<Scenario, Integer> scenarios = new EnumMap<>(Scenario.class);
        for (Scenario scenario : Scenario.values()) {
            scenarios.put(scenario, integer(properties, scenarioKey(scenario)));
        }
        int requestCount = 0;
        try {
            for (int count : scenarios.values()) requestCount = Math.addExact(requestCount, count);
        } catch (ArithmeticException exception) {
            throw new IllegalArgumentException("workload scenario counts exceed the supported request count", exception);
        }
        SyntheticWorkloadConfiguration workload = new SyntheticWorkloadConfiguration(
                required(properties, "workload.id"), requestCount, longValue(properties, "workload.seed"),
                required(properties, "workload.generator-version"),
                enumValue(RequestProfile.class, properties, "workload.profile"),
                new PolicyReference(required(properties, "workload.policy-id"),
                        required(properties, "workload.policy-version")),
                enumValue(ScreeningPurpose.class, properties, "workload.purpose"),
                instant(properties, "workload.first-evaluation-time"),
                longValue(properties, "workload.evaluation-interval-ms"), scenarios);
        return new LaboratoryConfiguration(vocabulary, population, dataset, workload);
    }

    public static Map<String, String> values(LaboratoryConfiguration configuration) {
        TreeMap<String, String> values = new TreeMap<>();
        values.put(SCHEMA, LaboratoryConfiguration.SCHEMA_VERSION);
        values.put("vocabulary.version", configuration.vocabularyVersion());
        PopulationConfiguration population = configuration.population();
        values.put("population.id", population.populationId());
        values.put("population.people", Integer.toString(population.peopleCount()));
        values.put("population.organisations", Integer.toString(population.organisationCount()));
        values.put("population.aliases", Integer.toString(population.aliasesPerIdentity()));
        values.put("population.seed", Long.toString(population.seed()));
        values.put("population.generator-version", population.generatorVersion());
        SyntheticDatasetConfiguration dataset = configuration.dataset();
        values.put("dataset.id", dataset.identity().datasetId());
        values.put("dataset.version", dataset.identity().version());
        values.put("dataset.authority", dataset.authority());
        values.put("dataset.source-a", dataset.sourceA());
        values.put("dataset.source-b", dataset.sourceB());
        values.put("dataset.source-a-records", Integer.toString(dataset.sourceARecordCount()));
        values.put("dataset.source-b-records", Integer.toString(dataset.sourceBRecordCount()));
        values.put("dataset.aliases", Integer.toString(dataset.aliasesPerRecord()));
        values.put("dataset.overlap", Integer.toString(dataset.overlapCount()));
        values.put("dataset.seed", Long.toString(dataset.seed()));
        values.put("dataset.generator-version", dataset.generatorVersion());
        SyntheticWorkloadConfiguration workload = configuration.workload();
        values.put("workload.id", workload.workloadId());
        values.put("workload.seed", Long.toString(workload.seed()));
        values.put("workload.generator-version", workload.generatorVersion());
        values.put("workload.profile", workload.profile().name());
        values.put("workload.policy-id", workload.policy().policyId());
        values.put("workload.policy-version", workload.policy().version());
        values.put("workload.purpose", workload.purpose().name());
        values.put("workload.first-evaluation-time", workload.firstEvaluationTime().toString());
        values.put("workload.evaluation-interval-ms", Long.toString(workload.evaluationIntervalMillis()));
        workload.scenarioCounts().forEach((scenario, count) -> values.put(scenarioKey(scenario), count.toString()));
        return Collections.unmodifiableMap(values);
    }

    public static void write(Path path, LaboratoryConfiguration configuration, boolean force) throws IOException {
        Path absolute = path.toAbsolutePath();
        Path parent = absolute.getParent();
        if (parent != null) {
            Files.createDirectories(parent);
        }
        StandardOpenOption[] options = force
                ? new StandardOpenOption[] {StandardOpenOption.CREATE, StandardOpenOption.TRUNCATE_EXISTING,
                        StandardOpenOption.WRITE}
                : new StandardOpenOption[] {StandardOpenOption.CREATE_NEW, StandardOpenOption.WRITE};
        try (BufferedWriter writer = Files.newBufferedWriter(absolute, StandardCharsets.UTF_8, options)) {
            Properties properties = new Properties();
            values(configuration).forEach(properties::setProperty);
            properties.store(writer, "ScreeningLab configuration; scenario counts determine request count");
        }
    }

    public static String scenarioKey(Scenario scenario) {
        return "workload.scenario." + scenario.name().toLowerCase(Locale.ROOT).replace('_', '-');
    }

    private static Set<String> allowedKeys() {
        Set<String> all = new java.util.HashSet<>(values(LaboratoryConfiguration.defaults()).keySet());
        return Set.copyOf(all);
    }

    private static String required(Properties properties, String key) {
        String value = properties.getProperty(key);
        if (value == null || value.isBlank()) {
            throw new IllegalArgumentException("missing or blank configuration key: " + key);
        }
        return value;
    }

    private static int integer(Properties properties, String key) {
        try {
            return Integer.parseInt(required(properties, key));
        } catch (NumberFormatException exception) {
            throw new IllegalArgumentException("invalid integer for " + key, exception);
        }
    }

    private static long longValue(Properties properties, String key) {
        try {
            return Long.parseLong(required(properties, key));
        } catch (NumberFormatException exception) {
            throw new IllegalArgumentException("invalid long integer for " + key, exception);
        }
    }

    private static Instant instant(Properties properties, String key) {
        try {
            return Instant.parse(required(properties, key));
        } catch (java.time.format.DateTimeParseException exception) {
            throw new IllegalArgumentException("invalid instant for " + key, exception);
        }
    }

    private static <E extends Enum<E>> E enumValue(Class<E> type, Properties properties, String key) {
        try {
            return Enum.valueOf(type, required(properties, key));
        } catch (IllegalArgumentException exception) {
            throw new IllegalArgumentException("invalid value for " + key + ": " + properties.getProperty(key),
                    exception);
        }
    }
}
