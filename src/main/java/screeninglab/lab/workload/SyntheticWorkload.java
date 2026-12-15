package screeninglab.lab.workload;

import java.time.DateTimeException;
import java.time.Instant;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Objects;
import java.util.Set;
import screeninglab.domain.identity.AttributeProvenance;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.identity.SubjectId;
import screeninglab.domain.identity.SubjectType;
import screeninglab.domain.input.EvaluationContext;
import screeninglab.domain.input.RequestId;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.input.ScreeningSubject;
import screeninglab.domain.input.SourceReference;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.lab.synthetic.DeterministicPermutation;
import screeninglab.lab.synthetic.DeterministicValues;
import screeninglab.lab.synthetic.FingerprintWriter;
import screeninglab.lab.synthetic.population.SyntheticIdentityId;
import screeninglab.lab.synthetic.population.SyntheticPopulation;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsDataset;

/** Finite deterministic workload with random-access requests and separate identity ground truth. */
public final class SyntheticWorkload {
    public static final String GENERATOR_VERSION = "request-workload-v1";

    private final SyntheticWorkloadConfiguration configuration;
    private final SyntheticPopulation population;
    private final SyntheticSanctionsDataset dataset;
    private final DeterministicPermutation scenarioPermutation;
    private final String configurationFingerprint;
    private final long unlistedCount;

    public SyntheticWorkload(
            SyntheticWorkloadConfiguration configuration,
            SyntheticPopulation population,
            SyntheticSanctionsDataset dataset) {
        this.configuration = Objects.requireNonNull(configuration, "configuration");
        this.population = Objects.requireNonNull(population, "population");
        this.dataset = Objects.requireNonNull(dataset, "dataset");
        if (!dataset.populationId().equals(population.configuration().populationId())
                || dataset.populationSize() != population.size()
                || !dataset.populationConfigurationFingerprint().equals(population.configurationFingerprint())) {
            throw new IllegalArgumentException("dataset and workload must use the same population");
        }
        validateFeasibility();
        this.unlistedCount = population.size() - dataset.distinctIdentityCount();
        this.scenarioPermutation = new DeterministicPermutation(configuration.requestCount(),
                configuration.seed(), configuration.generatorVersion(), "scenario-assignment");
        this.configurationFingerprint = buildConfigurationFingerprint();
    }

    public SyntheticWorkloadConfiguration configuration() { return configuration; }
    public SyntheticSanctionsDataset dataset() { return dataset; }
    public String configurationFingerprint() { return configurationFingerprint; }
    public int size() { return configuration.requestCount(); }

    public GeneratedRequest requestAt(long ordinal) {
        if (ordinal < 0 || ordinal >= configuration.requestCount()) {
            throw new IndexOutOfBoundsException("request ordinal out of range: " + ordinal);
        }
        int requestOrdinal = Math.toIntExact(ordinal);
        Scenario scenario = scenarioAt(requestOrdinal);
        int subjectCount = configuration.profile().subjectCount();
        SyntheticIdentityId[] identities = new SyntheticIdentityId[subjectCount];
        String[] presentedNames = new String[subjectCount];
        SyntheticIdentityId reservedUnlistedIdentity = null;

        switch (scenario) {
            case CLEAN_NEGATIVE -> { }
            case EXACT_PRIMARY -> setSingleListedTarget(ordinal, identities, presentedNames, false);
            case EXACT_ALIAS -> setSingleListedTarget(ordinal, identities, presentedNames, true);
            case CASE_VARIATION -> {
                SyntheticIdentityId identityId = chooseListedIdentity(ordinal, "case-target", 0);
                identities[0] = identityId;
                presentedNames[0] = population.primaryNameAt(identityId.ordinal()).toUpperCase(Locale.ROOT);
            }
            case IDENTICAL_NAME_COLLISION -> {
                long rank = chooseUnlistedRank(ordinal, "collision-target");
                reservedUnlistedIdentity = dataset.unlistedIdentityAt(rank);
                identities[0] = reservedUnlistedIdentity;
                int nameRank = chooseRank(ordinal, "collision-listed-name", dataset.searchableNameEntryCount(), 0);
                presentedNames[0] = dataset.searchableNameAt(nameRank).value();
            }
            case CROSS_SOURCE_LISTING -> {
                SyntheticIdentityId identityId = dataset.crossSourceIdentityAt(chooseRank(
                        ordinal, "cross-source-target", dataset.crossSourceIdentityIds().size(), 0));
                setPrimaryTarget(0, identityId, identities, presentedNames);
            }
            case MULTIPLE_LISTED_SUBJECTS -> {
                int count = dataset.listedIdentityIds().size();
                int first = chooseRank(ordinal, "multiple-listed-target", count, 0);
                setPrimaryTarget(0, dataset.listedIdentityAt(first), identities, presentedNames);
                setPrimaryTarget(1, dataset.listedIdentityAt((first + 1) % count), identities, presentedNames);
            }
            case REPEATED_IDENTITY -> {
                SyntheticIdentityId identityId = chooseListedIdentity(ordinal, "repeated-listed-target", 0);
                setPrimaryTarget(0, identityId, identities, presentedNames);
                setPrimaryTarget(1, identityId, identities, presentedNames);
            }
        }

        fillCleanNegativeSubjects(ordinal, reservedUnlistedIdentity, identities, presentedNames);
        return buildGeneratedRequest(ordinal, scenario, identities, presentedNames);
    }

    /** Streams requests and associated truth through the documented length-prefixed encoder. */
    public String contentFingerprint() {
        FingerprintWriter writer = new FingerprintWriter()
                .putString("screeninglab-workload-content-v1")
                .putString(configurationFingerprint)
                .putInt(configuration.requestCount());
        for (int ordinal = 0; ordinal < configuration.requestCount(); ordinal++) {
            GeneratedRequest generated = requestAt(ordinal);
            writer.putString(generated.scenario().name());
            putRequest(writer, generated.request());
            putTruth(writer, generated.truth());
        }
        return writer.finishHex();
    }

    private Scenario scenarioAt(int ordinal) {
        int slot = scenarioPermutation.at(ordinal);
        for (Scenario scenario : Scenario.values()) {
            int count = configuration.scenarioCounts().get(scenario);
            if (slot < count) {
                return scenario;
            }
            slot -= count;
        }
        throw new IllegalStateException("scenario permutation produced an invalid slot");
    }

    private void setSingleListedTarget(long ordinal, SyntheticIdentityId[] identities,
                                       String[] names, boolean alias) {
        SyntheticIdentityId identityId = chooseListedIdentity(
                ordinal, alias ? "alias-target" : "primary-target", 0);
        identities[0] = identityId;
        names[0] = alias
                ? dataset.firstEntityFor(identityId).names().get(1).value()
                : population.primaryNameAt(identityId.ordinal());
    }

    private SyntheticIdentityId chooseListedIdentity(long ordinal, String namespace, long draw) {
        int rank = chooseRank(ordinal, namespace, dataset.listedIdentityIds().size(), draw);
        return dataset.listedIdentityAt(rank);
    }

    private void setPrimaryTarget(int position, SyntheticIdentityId identityId,
                                  SyntheticIdentityId[] identities, String[] names) {
        identities[position] = identityId;
        names[position] = population.primaryNameAt(identityId.ordinal());
    }

    private void fillCleanNegativeSubjects(long ordinal, SyntheticIdentityId reservedUnlistedIdentity,
                                           SyntheticIdentityId[] identities, String[] names) {
        Set<SyntheticIdentityId> usedUnlistedIdentities = new HashSet<>();
        if (reservedUnlistedIdentity != null) {
            usedUnlistedIdentities.add(reservedUnlistedIdentity);
        }
        if (unlistedCount == 0) {
            return;
        }
        for (int pass = 0; pass < 2; pass++) {
            for (int position = 0; position < identities.length; position++) {
                if (identities[position] != null) {
                    continue;
                }
                boolean organisation = configuration.profile().requiresOrganisationAt(position);
                if (organisation != (pass == 0)) {
                    continue;
                }
                long candidateCount = organisation ? dataset.unlistedOrganisationCount() : unlistedCount;
                if (candidateCount == 0) {
                    throw new IllegalStateException("validated clean-negative identities could not be selected");
                }
                long start = DeterministicValues.index(configuration.seed(), configuration.generatorVersion(),
                        "clean-negative-fillers/" + position, ordinal, 0, Math.toIntExact(candidateCount));
                boolean selected = false;
                for (int attempt = 0; attempt <= identities.length; attempt++) {
                    long rank = (start + attempt) % candidateCount;
                    SyntheticIdentityId candidate = organisation
                            ? dataset.unlistedOrganisationAt(rank) : dataset.unlistedIdentityAt(rank);
                    if (usedUnlistedIdentities.add(candidate)) {
                        identities[position] = candidate;
                        names[position] = population.primaryNameAt(candidate.ordinal());
                        selected = true;
                        break;
                    }
                }
                if (!selected) {
                    throw new IllegalStateException("validated clean-negative identities could not be selected");
                }
            }
        }
    }

    private long chooseUnlistedRank(long ordinal, String namespace) {
        if (unlistedCount == 0) {
            throw new IllegalStateException("no unlisted identities are available");
        }
        return DeterministicValues.index(configuration.seed(), configuration.generatorVersion(),
                namespace, ordinal, 0, Math.toIntExact(unlistedCount));
    }

    private int chooseRank(long ordinal, String namespace, int bound, long draw) {
        return DeterministicValues.index(configuration.seed(), configuration.generatorVersion(),
                namespace, ordinal, draw, bound);
    }

    private GeneratedRequest buildGeneratedRequest(long ordinal, Scenario scenario,
                                                   SyntheticIdentityId[] identities, String[] names) {
        RequestId requestId = new RequestId(configuration.workloadId() + "/request/" + ordinal);
        List<ScreeningSubject> subjects = new ArrayList<>(identities.length);
        List<SubjectTruth> subjectTruths = new ArrayList<>(identities.length);
        for (int position = 0; position < identities.length; position++) {
            if (identities[position] == null || names[position] == null) {
                throw new IllegalStateException("scenario construction left a subject unassigned");
            }
            SubjectId subjectId = new SubjectId(requestId.value() + "/subject/" + position);
            SubjectType subjectType = configuration.profile().typeAt(
                    position, population.typeAt(identities[position].ordinal()));
            IdentityName name = new IdentityName(names[position], new AttributeProvenance(
                    "synthetic-workload", requestId.value(), "subject-" + position + "-name-0"));
            subjects.add(new ScreeningSubject(subjectId, subjectType,
                    configuration.profile().roleAt(position), List.of(name)));
            subjectTruths.add(new SubjectTruth(subjectId, identities[position], dataset.recordsFor(identities[position])));
        }
        long timeOffset = Math.multiplyExact(ordinal, configuration.evaluationIntervalMillis());
        Instant evaluatedAt = configuration.firstEvaluationTime().plusMillis(timeOffset);
        ScreeningRequest request = new ScreeningRequest(requestId,
                new SourceReference(configuration.workloadId() + "/activity/" + ordinal),
                new EvaluationContext(evaluatedAt), configuration.purpose(), configuration.policy(), subjects);
        RequestTruth truth = new RequestTruth(requestId, dataset.canonicalDataset().identity(),
                dataset.contentFingerprint(), subjectTruths);
        return new GeneratedRequest(ordinal, configurationFingerprint, scenario, request, truth);
    }

    private void validateFeasibility() {
        if (configuration.requestCount() > 0) {
            try {
                long lastOffset = Math.multiplyExact(configuration.requestCount() - 1L,
                        configuration.evaluationIntervalMillis());
                configuration.firstEvaluationTime().plusMillis(lastOffset);
            } catch (ArithmeticException | DateTimeException exception) {
                throw new IllegalArgumentException("last request evaluation time is outside the supported range", exception);
            }
        }
        int requiredListed = 0;
        long minimumUnlisted = 0;
        boolean collisionScenario = false;
        int subjects = configuration.profile().subjectCount();
        for (Scenario scenario : Scenario.values()) {
            if (configuration.scenarioCounts().get(scenario) == 0) {
                continue;
            }
            switch (scenario) {
                case CLEAN_NEGATIVE -> minimumUnlisted = Math.max(minimumUnlisted, subjects);
                case EXACT_PRIMARY, CASE_VARIATION -> {
                    requiredListed = Math.max(requiredListed, 1);
                    minimumUnlisted = Math.max(minimumUnlisted, subjects - 1L);
                }
                case EXACT_ALIAS -> {
                    requiredListed = Math.max(requiredListed, 1);
                    minimumUnlisted = Math.max(minimumUnlisted, subjects - 1L);
                    if (dataset.configuration().aliasesPerRecord() == 0) {
                        throw new IllegalArgumentException("exact-alias scenario requires at least one alias per record");
                    }
                }
                case IDENTICAL_NAME_COLLISION -> {
                    requiredListed = Math.max(requiredListed, 1);
                    minimumUnlisted = Math.max(minimumUnlisted, subjects);
                    collisionScenario = true;
                }
                case CROSS_SOURCE_LISTING -> {
                    if (dataset.crossSourceIdentityIds().isEmpty()) {
                        throw new IllegalArgumentException("cross-source scenario requires positive source overlap");
                    }
                    minimumUnlisted = Math.max(minimumUnlisted, subjects - 1L);
                }
                case MULTIPLE_LISTED_SUBJECTS -> {
                    requiredListed = Math.max(requiredListed, 2);
                    minimumUnlisted = Math.max(minimumUnlisted, subjects - 2L);
                }
                case REPEATED_IDENTITY -> {
                    requiredListed = Math.max(requiredListed, 1);
                    minimumUnlisted = Math.max(minimumUnlisted, subjects - 2L);
                }
            }
            if ((scenario == Scenario.MULTIPLE_LISTED_SUBJECTS || scenario == Scenario.REPEATED_IDENTITY)
                    && subjects < 2) {
                throw new IllegalArgumentException(scenario + " requires a profile with at least two subjects");
            }
        }
        if (dataset.distinctIdentityCount() < requiredListed) {
            throw new IllegalArgumentException("scenario composition requires more listed identities");
        }
        if (population.size() - dataset.distinctIdentityCount() < minimumUnlisted) {
            throw new IllegalArgumentException("scenario composition requires more unlisted identities for clean fillers");
        }
        if (configuration.requestCount() > 0) {
            long requiredUnlistedOrganisations = configuration.profile().organisationPositionCount();
            if (collisionScenario) {
                requiredUnlistedOrganisations++;
            }
            if (dataset.unlistedOrganisationCount() < requiredUnlistedOrganisations) {
                throw new IllegalArgumentException("profile and scenario composition require more unlisted organisations");
            }
        }
    }

    private String buildConfigurationFingerprint() {
        FingerprintWriter writer = new FingerprintWriter()
                .putString("screeninglab-workload-config-v1")
                .putString(configuration.workloadId())
                .putInt(configuration.requestCount())
                .putLong(configuration.seed())
                .putString(configuration.generatorVersion())
                .putString(GENERATOR_VERSION)
                .putString(DeterministicValues.ALGORITHM)
                .putString(configuration.profile().name())
                .putString(configuration.policy().policyId())
                .putString(configuration.policy().version())
                .putString(configuration.purpose().name())
                .putLong(configuration.firstEvaluationTime().getEpochSecond())
                .putInt(configuration.firstEvaluationTime().getNano())
                .putLong(configuration.evaluationIntervalMillis())
                .putString(dataset.canonicalDataset().identity().datasetId())
                .putString(dataset.canonicalDataset().identity().version())
                .putString(dataset.configurationFingerprint())
                .putString(dataset.contentFingerprint());
        for (Scenario scenario : Scenario.values()) {
            writer.putString(scenario.name()).putInt(configuration.scenarioCounts().get(scenario));
        }
        return writer.finishHex();
    }

    private static void putRequest(FingerprintWriter writer, ScreeningRequest request) {
        writer.putString(request.id().value())
                .putString(request.sourceReference().value())
                .putLong(request.context().evaluatedAt().getEpochSecond())
                .putInt(request.context().evaluatedAt().getNano())
                .putString(request.purpose().name())
                .putString(request.policy().policyId())
                .putString(request.policy().version())
                .putInt(request.subjects().size());
        for (ScreeningSubject subject : request.subjects()) {
            writer.putString(subject.id().value())
                    .putString(subject.type().name())
                    .putString(subject.role().value())
                    .putInt(subject.names().size());
            for (IdentityName name : subject.names()) {
                writer.putString(name.value())
                        .putString(name.provenance().source())
                        .putString(name.provenance().recordReference())
                        .putString(name.provenance().attributeReference());
            }
        }
    }

    private static void putTruth(FingerprintWriter writer, RequestTruth truth) {
        writer.putString(truth.requestId().value())
                .putString(truth.datasetIdentity().datasetId())
                .putString(truth.datasetIdentity().version())
                .putString(truth.datasetContentFingerprint())
                .putInt(truth.subjects().size());
        for (SubjectTruth subject : truth.subjects()) {
            writer.putString(subject.subjectId().value())
                    .putString(subject.syntheticIdentityId().populationId())
                    .putLong(subject.syntheticIdentityId().ordinal())
                    .putInt(subject.sourceIdentities().size());
            for (SourceIdentity sourceIdentity : subject.sourceIdentities()) {
                writer.putString(sourceIdentity.authority())
                        .putString(sourceIdentity.source())
                        .putString(sourceIdentity.recordId());
            }
        }
    }
}
