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
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.normalization.NormalizationMode;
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
        String version = required(properties, SCHEMA);
        if (!version.equals("1") && !LaboratoryConfiguration.SCHEMA_VERSION.equals(version)) {
            throw new IllegalArgumentException("unsupported configuration schema version: " + version);
        }
        Set<String> allowed = allowedKeys(version.equals("2") ? properties : null);
        for (String key : properties.stringPropertyNames()) if (!allowed.contains(key))
            throw new IllegalArgumentException("unknown configuration key: " + key);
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
        if (version.equals("1")) return new LaboratoryConfiguration(vocabulary, population, dataset, workload);
        String snapshotId = required(properties, "snapshot.id");
        int policyCount = integer(properties, "policy.count");
        if (policyCount < 1 || policyCount > LaboratoryConfiguration.MAX_POLICIES)
            throw new IllegalArgumentException("policy.count must be between 1 and " + LaboratoryConfiguration.MAX_POLICIES);
        java.util.ArrayList<ScreeningProfile> policies = new java.util.ArrayList<>();
        for (int i = 0; i < policyCount; i++) {
            String prefix = "policy." + i + ".";
            int applicableCount = boundedCount(properties, prefix + "applicable-role-count", 64);
            int requiredCount = boundedCount(properties, prefix + "required-role-count", 64);
            int datasetCount = boundedCount(properties, prefix + "dataset-count", 32);
            int strategyCount = boundedCount(properties, prefix + "strategy-count", 16);
            java.util.Set<SubjectRole> applicable = new java.util.HashSet<>();
            java.util.Set<SubjectRole> requiredRoles = new java.util.HashSet<>();
            java.util.ArrayList<DatasetIdentity> refs = new java.util.ArrayList<>();
            java.util.Set<MatchingStrategy> strategies = new java.util.HashSet<>();
            for (int n = 0; n < applicableCount; n++) if (!applicable.add(new SubjectRole(required(properties, prefix + "applicable-role." + n))))
                throw new IllegalArgumentException("duplicate applicable role in policy " + i);
            for (int n = 0; n < requiredCount; n++) if (!requiredRoles.add(new SubjectRole(required(properties, prefix + "required-role." + n))))
                throw new IllegalArgumentException("duplicate required role in policy " + i);
            for (int n = 0; n < datasetCount; n++) refs.add(new DatasetIdentity(
                    required(properties, prefix + "dataset." + n + ".id"), required(properties, prefix + "dataset." + n + ".version")));
            for (int n = 0; n < strategyCount; n++) if (!strategies.add(enumValue(MatchingStrategy.class, properties, prefix + "strategy." + n)))
                throw new IllegalArgumentException("duplicate matching strategy in policy " + i);
            NormalizationMode mode = enumValue(NormalizationMode.class, properties, prefix + "normalization-mode");
            String normalizationVersion = required(properties, prefix + "normalization-version");
            if (!mode.version().equals(normalizationVersion)) throw new IllegalArgumentException("unsupported normalization version for policy " + i);
            policies.add(new ScreeningProfile(new PolicyReference(required(properties, prefix + "id"),
                    required(properties, prefix + "version")), applicable, requiredRoles, refs, strategies, mode));
        }
        return new LaboratoryConfiguration(vocabulary, population, dataset, workload, snapshotId, policies);
    }

    public static Map<String, String> values(LaboratoryConfiguration configuration) {
        TreeMap<String, String> values = new TreeMap<>();
        values.put(SCHEMA, LaboratoryConfiguration.SCHEMA_VERSION);
        values.put("snapshot.id", configuration.snapshotId());
        values.put("policy.count", Integer.toString(configuration.policies().size()));
        for (int i = 0; i < configuration.policies().size(); i++) {
            ScreeningProfile p = configuration.policies().get(i);
            String prefix = "policy." + i + ".";
            values.put(prefix + "id", p.identity().policyId());
            values.put(prefix + "version", p.identity().version());
            values.put(prefix + "applicable-role-count", Integer.toString(p.applicableRoles().size()));
            int n = 0; for (SubjectRole role : p.applicableRoles().stream().sorted(java.util.Comparator.comparing(SubjectRole::value)).toList())
                values.put(prefix + "applicable-role." + n++, role.value());
            values.put(prefix + "required-role-count", Integer.toString(p.requiredRoles().size()));
            n = 0; for (SubjectRole role : p.requiredRoles().stream().sorted(java.util.Comparator.comparing(SubjectRole::value)).toList())
                values.put(prefix + "required-role." + n++, role.value());
            values.put(prefix + "dataset-count", Integer.toString(p.datasets().size()));
            for (n = 0; n < p.datasets().size(); n++) {
                values.put(prefix + "dataset." + n + ".id", p.datasets().get(n).datasetId());
                values.put(prefix + "dataset." + n + ".version", p.datasets().get(n).version());
            }
            values.put(prefix + "strategy-count", Integer.toString(p.strategies().size()));
            n = 0; for (MatchingStrategy strategy : p.strategies()) values.put(prefix + "strategy." + n++, strategy.name());
            values.put(prefix + "normalization-mode", p.normalizationMode().name());
            values.put(prefix + "normalization-version", p.normalizationMode().version());
        }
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

    private static Set<String> allowedKeys(Properties properties) {
        Set<String> all = new java.util.HashSet<>(values(LaboratoryConfiguration.defaults()).keySet());
        all.removeIf(key -> key.startsWith("policy.") || key.equals("snapshot.id"));
        if (properties != null) {
            all.add("snapshot.id"); all.add("policy.count");
            int count = integer(properties, "policy.count");
            if (count < 1 || count > LaboratoryConfiguration.MAX_POLICIES) throw new IllegalArgumentException("policy.count must be between 1 and " + LaboratoryConfiguration.MAX_POLICIES);
            for (int i = 0; i < count; i++) {
                String p = "policy." + i + ".";
                for (String key : Set.of("id", "version", "applicable-role-count", "required-role-count", "dataset-count", "strategy-count", "normalization-mode", "normalization-version")) all.add(p + key);
                int applicable = boundedCount(properties, p + "applicable-role-count", 64);
                int required = boundedCount(properties, p + "required-role-count", 64);
                int datasets = boundedCount(properties, p + "dataset-count", 32);
                int strategies = boundedCount(properties, p + "strategy-count", 16);
                for (int n = 0; n < applicable; n++) all.add(p + "applicable-role." + n);
                for (int n = 0; n < required; n++) all.add(p + "required-role." + n);
                for (int n = 0; n < datasets; n++) { all.add(p + "dataset." + n + ".id"); all.add(p + "dataset." + n + ".version"); }
                for (int n = 0; n < strategies; n++) all.add(p + "strategy." + n);
            }
        }
        return Set.copyOf(all);
    }

    private static int boundedCount(Properties properties, String key, int max) {
        int count = integer(properties, key);
        if (count < 0 || count > max) throw new IllegalArgumentException(key + " exceeds limit " + max);
        return count;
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
