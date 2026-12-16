package screeninglab.lab.session;

import java.time.Instant;
import java.time.DateTimeException;
import java.util.EnumMap;
import java.util.Map;
import java.util.Objects;
import java.util.List;
import java.util.Set;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.input.ScreeningPurpose;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.normalization.NormalizationMode;
import screeninglab.lab.synthetic.population.NameVocabulary;
import screeninglab.lab.synthetic.population.PopulationConfiguration;
import screeninglab.lab.synthetic.population.SyntheticPopulation;
import screeninglab.lab.synthetic.sanctions.SyntheticDatasetConfiguration;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsGenerator;
import screeninglab.lab.workload.RequestProfile;
import screeninglab.lab.workload.Scenario;
import screeninglab.lab.workload.SyntheticWorkload;
import screeninglab.lab.workload.SyntheticWorkloadConfiguration;

/** Complete reproducible inputs for the interactive laboratory. */
public record LaboratoryConfiguration(
        String vocabularyVersion,
        PopulationConfiguration population,
        SyntheticDatasetConfiguration dataset,
        SyntheticWorkloadConfiguration workload,
        String snapshotId,
        List<ScreeningProfile> policies) {
    public static final String SCHEMA_VERSION = "2";
    public static final int MAX_POLICIES = 16;
    public static final int MAX_TEXT_FIELD_CHARS = 256;
    public static final int MAX_ALIASES_PER_IDENTITY = 100;
    public static final int MAX_POPULATION_IDENTITIES = 10_000_000;
    public static final int MAX_DATASET_RECORDS = 100_000;
    public static final int MAX_DATASET_NAME_ENTRIES = 1_000_000;
    public static final int MAX_WORKLOAD_REQUESTS = 1_000_000;

    public LaboratoryConfiguration {
        requireText(vocabularyVersion, "vocabularyVersion");
        Objects.requireNonNull(population, "population");
        Objects.requireNonNull(dataset, "dataset");
        Objects.requireNonNull(workload, "workload");
        requireBoundedText(snapshotId, "snapshot.id");
        policies = List.copyOf(Objects.requireNonNull(policies, "policies"));
        if (policies.isEmpty()) throw new IllegalArgumentException("at least one screening policy is required");
        if (policies.size() > MAX_POLICIES) throw new IllegalArgumentException("policy count exceeds laboratory limit of " + MAX_POLICIES);
        java.util.HashSet<PolicyReference> policyIds = new java.util.HashSet<>();
        for (ScreeningProfile policy : policies) {
            requireBoundedText(policy.identity().policyId(), "policy.id");
            requireBoundedText(policy.identity().version(), "policy.version");
            for (SubjectRole role : policy.applicableRoles()) requireBoundedText(role.value(), "policy.applicable-role");
            for (SubjectRole role : policy.requiredRoles()) requireBoundedText(role.value(), "policy.required-role");
            for (DatasetIdentity ref : policy.datasets()) {
                requireBoundedText(ref.datasetId(), "policy.dataset-id");
                requireBoundedText(ref.version(), "policy.dataset-version");
            }
            if (!policyIds.add(policy.identity())) throw new IllegalArgumentException("duplicate policy identity: " + policy.identity());
            if (policy.applicableRoles().isEmpty() || policy.datasets().isEmpty() || policy.strategies().isEmpty())
                throw new IllegalArgumentException("policy " + policy.identity() + " requires roles, datasets and strategies");
            if (!policy.applicableRoles().containsAll(policy.requiredRoles()))
                throw new IllegalArgumentException("policy " + policy.identity() + " has required roles outside applicable roles");
            if (!policy.strategies().equals(Set.of(MatchingStrategy.EXACT_NAME)))
                throw new IllegalArgumentException("policy " + policy.identity() + " uses unsupported matching strategies");
            if (new java.util.HashSet<>(policy.datasets()).size() != policy.datasets().size())
                throw new IllegalArgumentException("policy " + policy.identity() + " has duplicate dataset references");
            for (DatasetIdentity ref : policy.datasets()) if (!ref.equals(dataset.identity()))
                throw new IllegalArgumentException("policy " + policy.identity() + " references unresolved dataset " + ref);
        }
        requireBoundedText(vocabularyVersion, "vocabulary.version");
        requireBoundedText(population.populationId(), "population.id");
        requireBoundedText(dataset.identity().datasetId(), "dataset.id");
        requireBoundedText(dataset.identity().version(), "dataset.version");
        requireBoundedText(dataset.authority(), "dataset.authority");
        requireBoundedText(dataset.sourceA(), "dataset.source-a");
        requireBoundedText(dataset.sourceB(), "dataset.source-b");
        requireBoundedText(workload.workloadId(), "workload.id");
        requireBoundedText(workload.policy().policyId(), "workload.policy-id");
        requireBoundedText(workload.policy().version(), "workload.policy-version");
        if (population.aliasesPerIdentity() > MAX_ALIASES_PER_IDENTITY) {
            throw new IllegalArgumentException("population.aliases exceeds laboratory limit of " + MAX_ALIASES_PER_IDENTITY);
        }
        long populationSize = (long) population.peopleCount() + population.organisationCount();
        if (populationSize > MAX_POPULATION_IDENTITIES) {
            throw new IllegalArgumentException("population exceeds laboratory limit of " + MAX_POPULATION_IDENTITIES);
        }
        if (dataset.recordCount() > MAX_DATASET_RECORDS) {
            throw new IllegalArgumentException("dataset exceeds laboratory limit of " + MAX_DATASET_RECORDS + " source records");
        }
        long nameEntries = (long) dataset.recordCount() * (dataset.aliasesPerRecord() + 1L);
        if (nameEntries > MAX_DATASET_NAME_ENTRIES) {
            throw new IllegalArgumentException("dataset exceeds laboratory limit of " + MAX_DATASET_NAME_ENTRIES + " searchable names");
        }
        if (workload.requestCount() > MAX_WORKLOAD_REQUESTS) {
            throw new IllegalArgumentException("workload exceeds laboratory limit of " + MAX_WORKLOAD_REQUESTS + " requests");
        }
        if (!NameVocabulary.loadBundled().version().equals(vocabularyVersion)) {
            throw new IllegalArgumentException("unsupported vocabulary version: " + vocabularyVersion);
        }
        requireVersion(population.generatorVersion(), SyntheticPopulation.GENERATOR_VERSION,
                "population.generator-version");
        requireVersion(dataset.generatorVersion(), SyntheticSanctionsGenerator.GENERATOR_VERSION,
                "dataset.generator-version");
        requireVersion(workload.generatorVersion(), SyntheticWorkload.GENERATOR_VERSION,
                "workload.generator-version");
        validateDependencies(population, dataset, workload);
    }

    public LaboratoryConfiguration(String vocabularyVersion, PopulationConfiguration population,
            SyntheticDatasetConfiguration dataset, SyntheticWorkloadConfiguration workload) {
        this(vocabularyVersion, population, dataset, workload, "lab-snapshot", defaultPolicies(dataset.identity()));
    }

    public static List<ScreeningProfile> defaultPolicies(DatasetIdentity dataset) {
        java.util.TreeSet<SubjectRole> roles = new java.util.TreeSet<>(java.util.Comparator.comparing(SubjectRole::value));
        for (String role : List.of("debtor", "creditor", "debtor-agent", "creditor-agent", "intermediary-agent",
                "remittance", "ultimate-debtor", "ultimate-creditor")) roles.add(new SubjectRole(role));
        for (int i = 9; i <= 32; i++) roles.add(new SubjectRole("related-party-" + i));
        Set<SubjectRole> required = Set.of(new SubjectRole("debtor"));
        return List.of(
                new ScreeningProfile(new PolicyReference("synthetic-policy", "1"), roles, required,
                        List.of(dataset), Set.of(MatchingStrategy.EXACT_NAME), NormalizationMode.NFC_LOWER_ROOT),
                new ScreeningProfile(new PolicyReference("synthetic-policy-identity", "1"), roles, required,
                        List.of(dataset), Set.of(MatchingStrategy.EXACT_NAME), NormalizationMode.IDENTITY));
    }

    public static LaboratoryConfiguration defaults() {
        PopulationConfiguration population = new PopulationConfiguration("lab-population", 600, 400, 2,
                17L, SyntheticPopulation.GENERATOR_VERSION);
        SyntheticDatasetConfiguration dataset = new SyntheticDatasetConfiguration(
                new DatasetIdentity("lab-dataset", "1"), "synthetic-authority", "source-a", "source-b",
                60, 40, 2, 20, 29L, SyntheticSanctionsGenerator.GENERATOR_VERSION);
        EnumMap<Scenario, Integer> scenarios = new EnumMap<>(Scenario.class);
        for (Scenario scenario : Scenario.values()) {
            scenarios.put(scenario, scenario == Scenario.CLEAN_NEGATIVE ? 23 : 11);
        }
        SyntheticWorkloadConfiguration workload = new SyntheticWorkloadConfiguration(
                "lab-workload", 100, 31L, SyntheticWorkload.GENERATOR_VERSION, RequestProfile.TYPICAL,
                new PolicyReference("synthetic-policy", "1"), ScreeningPurpose.EXECUTION,
                Instant.parse("2026-01-01T00:00:00Z"), 1_000L, scenarios);
        return new LaboratoryConfiguration(NameVocabulary.loadBundled().version(), population, dataset, workload);
    }

    public LaboratoryConfiguration withValue(String key, String value) {
        Objects.requireNonNull(key, "key");
        Objects.requireNonNull(value, "value");
        if (key.equals("workload.requests")) {
            throw new IllegalArgumentException("workload.requests is derived; edit workload.scenario.* counts");
        }
        PopulationConfiguration p = population;
        SyntheticDatasetConfiguration d = dataset;
        SyntheticWorkloadConfiguration w = workload;
        switch (key) {
            case "vocabulary.version" -> { return updated(value, p, d, w); }
            case "snapshot.id" -> { return new LaboratoryConfiguration(vocabularyVersion, p, d, w, value, policies); }
            case "population.id" -> p = new PopulationConfiguration(value, p.peopleCount(), p.organisationCount(),
                    p.aliasesPerIdentity(), p.seed(), p.generatorVersion());
            case "population.people" -> p = new PopulationConfiguration(p.populationId(), integer(value, key),
                    p.organisationCount(), p.aliasesPerIdentity(), p.seed(), p.generatorVersion());
            case "population.organisations" -> p = new PopulationConfiguration(p.populationId(), p.peopleCount(),
                    integer(value, key), p.aliasesPerIdentity(), p.seed(), p.generatorVersion());
            case "population.aliases" -> p = new PopulationConfiguration(p.populationId(), p.peopleCount(),
                    p.organisationCount(), integer(value, key), p.seed(), p.generatorVersion());
            case "population.seed" -> p = new PopulationConfiguration(p.populationId(), p.peopleCount(),
                    p.organisationCount(), p.aliasesPerIdentity(), longValue(value, key), p.generatorVersion());
            case "population.generator-version" -> p = new PopulationConfiguration(p.populationId(),
                    p.peopleCount(), p.organisationCount(), p.aliasesPerIdentity(), p.seed(), value);
            case "dataset.id" -> d = new SyntheticDatasetConfiguration(
                    new DatasetIdentity(value, d.identity().version()), d.authority(), d.sourceA(), d.sourceB(),
                    d.sourceARecordCount(), d.sourceBRecordCount(), d.aliasesPerRecord(), d.overlapCount(), d.seed(),
                    d.generatorVersion());
            case "dataset.version" -> d = new SyntheticDatasetConfiguration(
                    new DatasetIdentity(d.identity().datasetId(), value), d.authority(), d.sourceA(), d.sourceB(),
                    d.sourceARecordCount(), d.sourceBRecordCount(), d.aliasesPerRecord(), d.overlapCount(), d.seed(),
                    d.generatorVersion());
            case "dataset.authority" -> d = dataset(d.identity(), value, d.sourceA(), d.sourceB(),
                    d.sourceARecordCount(), d.sourceBRecordCount(), d.aliasesPerRecord(), d.overlapCount(),
                    d.seed(), d.generatorVersion());
            case "dataset.source-a" -> d = dataset(d.identity(), d.authority(), value, d.sourceB(),
                    d.sourceARecordCount(), d.sourceBRecordCount(), d.aliasesPerRecord(), d.overlapCount(),
                    d.seed(), d.generatorVersion());
            case "dataset.source-b" -> d = dataset(d.identity(), d.authority(), d.sourceA(), value,
                    d.sourceARecordCount(), d.sourceBRecordCount(), d.aliasesPerRecord(), d.overlapCount(),
                    d.seed(), d.generatorVersion());
            case "dataset.source-a-records" -> d = dataset(d.identity(), d.authority(), d.sourceA(), d.sourceB(),
                    integer(value, key), d.sourceBRecordCount(), d.aliasesPerRecord(), d.overlapCount(), d.seed(),
                    d.generatorVersion());
            case "dataset.source-b-records" -> d = dataset(d.identity(), d.authority(), d.sourceA(), d.sourceB(),
                    d.sourceARecordCount(), integer(value, key), d.aliasesPerRecord(), d.overlapCount(), d.seed(),
                    d.generatorVersion());
            case "dataset.aliases" -> d = dataset(d.identity(), d.authority(), d.sourceA(), d.sourceB(),
                    d.sourceARecordCount(), d.sourceBRecordCount(), integer(value, key), d.overlapCount(), d.seed(),
                    d.generatorVersion());
            case "dataset.overlap" -> d = dataset(d.identity(), d.authority(), d.sourceA(), d.sourceB(),
                    d.sourceARecordCount(), d.sourceBRecordCount(), d.aliasesPerRecord(), integer(value, key),
                    d.seed(), d.generatorVersion());
            case "dataset.seed" -> d = dataset(d.identity(), d.authority(), d.sourceA(), d.sourceB(),
                    d.sourceARecordCount(), d.sourceBRecordCount(), d.aliasesPerRecord(), d.overlapCount(),
                    longValue(value, key), d.generatorVersion());
            case "dataset.generator-version" -> d = dataset(d.identity(), d.authority(), d.sourceA(), d.sourceB(),
                    d.sourceARecordCount(), d.sourceBRecordCount(), d.aliasesPerRecord(), d.overlapCount(), d.seed(),
                    value);
            case "workload.id" -> w = workload(value, w.requestCount(), w.seed(), w.generatorVersion(), w.profile(),
                    w.policy(), w.purpose(), w.firstEvaluationTime(), w.evaluationIntervalMillis(), w.scenarioCounts());
            case "workload.seed" -> w = workload(w.workloadId(), w.requestCount(), longValue(value, key),
                    w.generatorVersion(), w.profile(), w.policy(), w.purpose(), w.firstEvaluationTime(),
                    w.evaluationIntervalMillis(), w.scenarioCounts());
            case "workload.generator-version" -> w = workload(w.workloadId(), w.requestCount(), w.seed(), value,
                    w.profile(), w.policy(), w.purpose(), w.firstEvaluationTime(), w.evaluationIntervalMillis(),
                    w.scenarioCounts());
            case "workload.profile" -> w = workload(w.workloadId(), w.requestCount(), w.seed(), w.generatorVersion(),
                    enumValue(RequestProfile.class, value, key), w.policy(), w.purpose(), w.firstEvaluationTime(),
                    w.evaluationIntervalMillis(), w.scenarioCounts());
            case "workload.policy-id" -> w = workload(w.workloadId(), w.requestCount(), w.seed(), w.generatorVersion(),
                    w.profile(), new PolicyReference(value, w.policy().version()), w.purpose(),
                    w.firstEvaluationTime(), w.evaluationIntervalMillis(), w.scenarioCounts());
            case "workload.policy-version" -> w = workload(w.workloadId(), w.requestCount(), w.seed(), w.generatorVersion(),
                    w.profile(), new PolicyReference(w.policy().policyId(), value), w.purpose(),
                    w.firstEvaluationTime(), w.evaluationIntervalMillis(), w.scenarioCounts());
            case "workload.purpose" -> w = workload(w.workloadId(), w.requestCount(), w.seed(), w.generatorVersion(),
                    w.profile(), w.policy(), enumValue(ScreeningPurpose.class, value, key), w.firstEvaluationTime(),
                    w.evaluationIntervalMillis(), w.scenarioCounts());
            case "workload.first-evaluation-time" -> w = workload(w.workloadId(), w.requestCount(), w.seed(),
                    w.generatorVersion(), w.profile(), w.policy(), w.purpose(), instant(value, key),
                    w.evaluationIntervalMillis(), w.scenarioCounts());
            case "workload.evaluation-interval-ms" -> w = workload(w.workloadId(), w.requestCount(), w.seed(),
                    w.generatorVersion(), w.profile(), w.policy(), w.purpose(), w.firstEvaluationTime(),
                    longValue(value, key), w.scenarioCounts());
            default -> {
                for (Scenario scenario : Scenario.values()) {
                    if (LaboratoryConfigFile.scenarioKey(scenario).equals(key)) {
                        EnumMap<Scenario, Integer> counts = new EnumMap<>(Scenario.class);
                        counts.putAll(w.scenarioCounts());
                        counts.put(scenario, integer(value, key));
                        int total = scenarioTotal(counts);
                        w = workload(w.workloadId(), total, w.seed(), w.generatorVersion(), w.profile(), w.policy(),
                                w.purpose(), w.firstEvaluationTime(), w.evaluationIntervalMillis(), counts);
                        return updated(vocabularyVersion, p, d, w);
                    }
                }
                throw new IllegalArgumentException("unknown configuration key: " + key);
            }
        }
        return updated(vocabularyVersion, p, d, w);
    }

    private LaboratoryConfiguration updated(String vocabulary, PopulationConfiguration p,
            SyntheticDatasetConfiguration d, SyntheticWorkloadConfiguration w) {
        List<ScreeningProfile> nextPolicies = policies;
        if (!dataset.identity().equals(d.identity())) {
            nextPolicies = policies.stream().map(policy -> new ScreeningProfile(policy.identity(),
                    policy.applicableRoles(), policy.requiredRoles(),
                    policy.datasets().stream().map(ref -> ref.equals(dataset.identity()) ? d.identity() : ref).toList(),
                    policy.strategies(), policy.normalizationMode())).toList();
        }
        return new LaboratoryConfiguration(vocabulary, p, d, w, snapshotId, nextPolicies);
    }

    private static SyntheticDatasetConfiguration dataset(
            DatasetIdentity identity, String authority, String sourceA, String sourceB,
            int countA, int countB, int aliases, int overlap,
            long seed, String generatorVersion) {
        return new SyntheticDatasetConfiguration(identity, authority, sourceA, sourceB, countA, countB,
                aliases, overlap, seed, generatorVersion);
    }

    private static SyntheticWorkloadConfiguration workload(
            String id, int count, long seed, String generatorVersion, RequestProfile profile,
            PolicyReference policy, ScreeningPurpose purpose, Instant time, long interval,
            Map<Scenario, Integer> scenarios) {
        return new SyntheticWorkloadConfiguration(id, count, seed, generatorVersion, profile, policy, purpose,
                time, interval, scenarios);
    }

    private static int integer(String value, String key) {
        try { return Integer.parseInt(value); }
        catch (NumberFormatException exception) { throw new IllegalArgumentException("invalid integer for " + key); }
    }

    private static long longValue(String value, String key) {
        try { return Long.parseLong(value); }
        catch (NumberFormatException exception) { throw new IllegalArgumentException("invalid long integer for " + key); }
    }

    private static Instant instant(String value, String key) {
        try { return Instant.parse(value); }
        catch (DateTimeException exception) { throw new IllegalArgumentException("invalid instant for " + key); }
    }

    private static int scenarioTotal(Map<Scenario, Integer> counts) {
        try { return counts.values().stream().mapToInt(Integer::intValue).reduce(0, Math::addExact); }
        catch (ArithmeticException exception) {
            throw new IllegalArgumentException("workload scenario counts exceed the supported request count", exception);
        }
    }

    private static <E extends Enum<E>> E enumValue(Class<E> type, String value, String key) {
        try { return Enum.valueOf(type, value); }
        catch (IllegalArgumentException exception) { throw new IllegalArgumentException("invalid value for " + key + ": " + value); }
    }

    private static void requireText(String value, String name) {
        Objects.requireNonNull(value, name);
        if (value.isBlank()) {
            throw new IllegalArgumentException(name + " must not be blank");
        }
    }

    private static void requireBoundedText(String value, String key) {
        if (value.length() > MAX_TEXT_FIELD_CHARS) {
            throw new IllegalArgumentException(key + " exceeds laboratory limit of " + MAX_TEXT_FIELD_CHARS + " characters");
        }
    }

    private static void requireVersion(String actual, String supported, String key) {
        if (!supported.equals(actual)) {
            throw new IllegalArgumentException("unsupported " + key + ": " + actual);
        }
    }

    private static void validateDependencies(
            PopulationConfiguration population,
            SyntheticDatasetConfiguration dataset,
            SyntheticWorkloadConfiguration workload) {
        long populationSize = (long) population.peopleCount() + population.organisationCount();
        long listedIdentities = dataset.distinctIdentityCount();
        if (listedIdentities > populationSize) {
            throw new IllegalArgumentException("dataset source counts and overlap require more identities than population size");
        }
        if (dataset.aliasesPerRecord() > population.aliasesPerIdentity()) {
            throw new IllegalArgumentException("dataset.aliases exceeds population.aliases");
        }
        if (workload.requestCount() == 0) return;

        int requiredListed = 0;
        long minimumUnlisted = 0;
        boolean collision = false;
        int subjectCount = workload.profile().subjectCount();
        for (Scenario scenario : Scenario.values()) {
            if (workload.scenarioCounts().get(scenario) == 0) continue;
            switch (scenario) {
                case CLEAN_NEGATIVE -> minimumUnlisted = Math.max(minimumUnlisted, subjectCount);
                case EXACT_PRIMARY, CASE_VARIATION -> {
                    requiredListed = Math.max(requiredListed, 1);
                    minimumUnlisted = Math.max(minimumUnlisted, subjectCount - 1L);
                }
                case EXACT_ALIAS -> {
                    requiredListed = Math.max(requiredListed, 1);
                    minimumUnlisted = Math.max(minimumUnlisted, subjectCount - 1L);
                    if (dataset.aliasesPerRecord() == 0) {
                        throw new IllegalArgumentException("exact-alias scenario requires at least one alias per record");
                    }
                }
                case IDENTICAL_NAME_COLLISION -> {
                    requiredListed = Math.max(requiredListed, 1);
                    minimumUnlisted = Math.max(minimumUnlisted, subjectCount);
                    collision = true;
                }
                case CROSS_SOURCE_LISTING -> {
                    if (dataset.overlapCount() == 0) {
                        throw new IllegalArgumentException("cross-source scenario requires positive source overlap");
                    }
                    requiredListed = Math.max(requiredListed, 1);
                    minimumUnlisted = Math.max(minimumUnlisted, subjectCount - 1L);
                }
                case MULTIPLE_LISTED_SUBJECTS -> {
                    if (subjectCount < 2) throw new IllegalArgumentException(scenario + " requires a profile with at least two subjects");
                    requiredListed = Math.max(requiredListed, 2);
                    minimumUnlisted = Math.max(minimumUnlisted, subjectCount - 2L);
                }
                case REPEATED_IDENTITY -> {
                    if (subjectCount < 2) throw new IllegalArgumentException(scenario + " requires a profile with at least two subjects");
                    requiredListed = Math.max(requiredListed, 1);
                    minimumUnlisted = Math.max(minimumUnlisted, subjectCount - 2L);
                }
            }
        }
        if (listedIdentities < requiredListed) {
            throw new IllegalArgumentException("scenario composition requires more listed identities");
        }
        if (populationSize - listedIdentities < minimumUnlisted) {
            throw new IllegalArgumentException("scenario composition requires more unlisted identities for clean fillers");
        }
        int requiredUnlistedOrganisations = workload.profile().organisationPositionCount() + (collision ? 1 : 0);
        if (requiredUnlistedOrganisations > population.organisationCount()) {
            throw new IllegalArgumentException("profile and scenario composition require more population organisations");
        }
        try {
            long totalInterval = Math.multiplyExact(workload.evaluationIntervalMillis(), workload.requestCount() - 1L);
            workload.firstEvaluationTime().plusMillis(totalInterval);
        } catch (ArithmeticException | DateTimeException exception) {
            throw new IllegalArgumentException("last request evaluation time is outside the supported range", exception);
        }
    }
}
