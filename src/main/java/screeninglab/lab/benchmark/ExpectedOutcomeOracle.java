package screeninglab.lab.benchmark;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import screeninglab.domain.identity.EngineIdentity;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.outcome.EvaluationAttribution;
import screeninglab.domain.outcome.ExecutionStatus;
import screeninglab.domain.outcome.MatchingEvidence;
import screeninglab.domain.outcome.OutcomeAttribution;
import screeninglab.domain.outcome.ScreeningDecision;
import screeninglab.domain.outcome.ScreeningFinding;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.domain.outcome.UnavailableAttribution;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.normalization.NormalizationMode;

/** Independent, source-data expected-outcome path used only while publishing fixture cases. */
final class ExpectedOutcomeOracle {
    private final Map<DatasetIdentity, SanctionsDataset> datasets;
    private final Map<IndexKey, NameIndex> indexes;
    private final Map<PolicyReference, ScreeningProfile> policies;
    private final SnapshotIdentity snapshot;

    ExpectedOutcomeOracle(List<SanctionsDataset> datasets, List<ScreeningProfile> policies,
            SnapshotIdentity snapshot) {
        this.datasets = datasets.stream().collect(java.util.stream.Collectors.toUnmodifiableMap(
                SanctionsDataset::identity, dataset -> dataset));
        this.policies = policies.stream().collect(java.util.stream.Collectors.toUnmodifiableMap(
                ScreeningProfile::identity, policy -> policy));
        this.snapshot = snapshot;
        java.util.HashMap<IndexKey, NameIndex> builtIndexes = new java.util.HashMap<>();
        for (ScreeningProfile policy : policies) for (DatasetIdentity datasetIdentity : policy.datasets()) {
            SanctionsDataset dataset = this.datasets.get(datasetIdentity);
            if (dataset != null) builtIndexes.put(new IndexKey(datasetIdentity, policy.normalizationMode()),
                    new NameIndex(dataset, policy.normalizationMode()));
        }
        this.indexes = Map.copyOf(builtIndexes);
    }

    ScreeningOutcome evaluate(ScreeningRequest request) {
        ScreeningProfile policy = policies.get(request.policy());
        if (policy == null) return rejected(request, "unknown policy");
        if (hasDuplicateSubjectIds(request)) return rejected(request, "duplicate subject identifiers");

        OutcomeAttribution attribution = new EvaluationAttribution(request.id(), request.context(), request.policy(),
                snapshot, EngineIdentityForFixture.EXPECTED);
        List<ScreeningFinding> findings = new ArrayList<>();
        Set<SubjectRole> rolesWithNames = new HashSet<>();
        boolean allSelectedHaveNames = true;
        int selectedSubjects = 0;
        NormalizationMode normalization = policy.normalizationMode();
        for (var subject : request.subjects()) {
            if (!policy.applicableRoles().contains(subject.role())) continue;
            selectedSubjects++;
            List<IdentityName> usableNames = subject.names().stream()
                    .filter(name -> !name.value().isEmpty() && !name.value().isBlank())
                    .toList();
            if (usableNames.isEmpty()) allSelectedHaveNames = false;
            else rolesWithNames.add(subject.role());
            for (DatasetIdentity datasetIdentity : policy.datasets()) {
                SanctionsDataset dataset = datasets.get(datasetIdentity);
                if (dataset == null) return evaluatedFailure(request, attribution);
                NameIndex index = indexes.get(new IndexKey(datasetIdentity, normalization));
                java.util.TreeMap<Integer, List<MatchingEvidence>> evidenceByEntity = new java.util.TreeMap<>();
                for (IdentityName subjectName : usableNames) {
                    String expectedValue = normalization.normalize(subjectName.value());
                    if (expectedValue.isEmpty() || expectedValue.isBlank()) continue;
                    for (NameOccurrence occurrence : index.matches(expectedValue)) {
                        evidenceByEntity.computeIfAbsent(occurrence.entityIndex(), ignored -> new ArrayList<>())
                                .add(new MatchingEvidence(subjectName, occurrence.name(), MatchingStrategy.EXACT_NAME));
                    }
                }
                evidenceByEntity.forEach((entityIndex, evidence) -> findings.add(new ScreeningFinding(subject.id(),
                        dataset.entities().get(entityIndex).identity(), evidence)));
            }
        }
        boolean complete = selectedSubjects > 0 && allSelectedHaveNames
                && rolesWithNames.containsAll(policy.requiredRoles());
        if (!complete) return new ScreeningOutcome(ExecutionStatus.INCOMPLETE, ScreeningDecision.UNDETERMINED,
                attribution, findings);
        return new ScreeningOutcome(ExecutionStatus.COMPLETED,
                findings.isEmpty() ? ScreeningDecision.NO_FINDING : ScreeningDecision.MATCH, attribution, findings);
    }

    private static ScreeningOutcome rejected(ScreeningRequest request, String reason) {
        return new ScreeningOutcome(ExecutionStatus.REJECTED, ScreeningDecision.UNDETERMINED,
                new UnavailableAttribution(reason), List.of());
    }

    private static ScreeningOutcome evaluatedFailure(ScreeningRequest request, OutcomeAttribution attribution) {
        return new ScreeningOutcome(ExecutionStatus.FAILED, ScreeningDecision.UNDETERMINED, attribution, List.of());
    }

    private static boolean hasDuplicateSubjectIds(ScreeningRequest request) {
        Set<String> ids = new HashSet<>();
        for (var subject : request.subjects()) if (!ids.add(subject.id().value())) return true;
        return false;
    }

    private record NameOccurrence(int entityIndex, IdentityName name) { }
    private record IndexKey(DatasetIdentity dataset, NormalizationMode normalization) { }

    private static final class NameIndex {
        private final Map<String, List<NameOccurrence>> names;

        NameIndex(SanctionsDataset dataset, NormalizationMode normalization) {
            java.util.HashMap<String, List<NameOccurrence>> mutable = new java.util.HashMap<>();
            for (int entityIndex = 0; entityIndex < dataset.entities().size(); entityIndex++) {
                var entity = dataset.entities().get(entityIndex);
                for (IdentityName name : entity.names()) mutable.computeIfAbsent(normalization.normalize(name.value()), ignored -> new ArrayList<>())
                        .add(new NameOccurrence(entityIndex, name));
            }
            java.util.HashMap<String, List<NameOccurrence>> immutable = new java.util.HashMap<>();
            mutable.forEach((key, value) -> immutable.put(key, List.copyOf(value)));
            names = Map.copyOf(immutable);
        }

        List<NameOccurrence> matches(String comparisonValue) {
            return names.getOrDefault(comparisonValue, List.of());
        }
    }

    /** Kept distinct from the M1.4 engine even though attribution is excluded from semantic comparison. */
    private static final class EngineIdentityForFixture {
        private static final EngineIdentity EXPECTED = new EngineIdentity("independent-fixture-oracle", "1");
    }
}
