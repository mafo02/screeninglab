package screeninglab.screening.reference;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.List;
import java.util.Objects;
import java.util.Set;
import screeninglab.domain.identity.EngineIdentity;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.identity.SubjectId;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.input.ScreeningSubject;
import screeninglab.domain.outcome.EvaluationAttribution;
import screeninglab.domain.outcome.ExecutionStatus;
import screeninglab.domain.outcome.MatchingEvidence;
import screeninglab.domain.outcome.OutcomeAttribution;
import screeninglab.domain.outcome.ScreeningDecision;
import screeninglab.domain.outcome.ScreeningFinding;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.domain.outcome.UnavailableAttribution;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.normalization.NormalizationMode;
import screeninglab.prepared.CompiledPolicy;
import screeninglab.prepared.CompiledSnapshot;
import screeninglab.prepared.PreparedDataset;
import screeninglab.prepared.PreparedEntity;
import screeninglab.prepared.PreparedName;
import screeninglab.screening.ScreeningEngine;

/** Straightforward exhaustive engine bound to one immutable compiled snapshot. */
public final class ReferenceScreeningEngine implements ScreeningEngine {
    public static final EngineIdentity IDENTITY = new EngineIdentity("reference-screening-engine", "1");

    private final CompiledSnapshot snapshot;

    public ReferenceScreeningEngine(CompiledSnapshot snapshot) {
        this.snapshot = Objects.requireNonNull(snapshot, "snapshot");
    }

    @Override public EngineIdentity identity() { return IDENTITY; }
    @Override public screeninglab.domain.snapshot.SnapshotIdentity snapshot() { return snapshot.manifest().identity(); }

    /** Admission category follows M1 policy resolution before duplicate-ID detection. */
    public String rejectionCategory(ScreeningRequest request) {
        if (!snapshot.policies().containsKey(request.policy())) return "UNKNOWN_POLICY";
        if (hasDuplicateSubjectIds(request.subjects())) return "DUPLICATE_SUBJECT_ID";
        return null;
    }

    @Override
    public ScreeningOutcome evaluate(ScreeningRequest request) {
        Objects.requireNonNull(request, "request");
        CompiledPolicy policy = snapshot.policies().get(request.policy());
        if (policy == null) {
            return rejected("unknown policy reference " + policyName(request) + " for request " + request.id().value()
                    + " evaluated at " + request.context().evaluatedAt() + " against snapshot " + snapshot().snapshotId()
                    + ":" + snapshot().version() + " and engine " + identity().name() + ":" + identity().version());
        }
        if (hasDuplicateSubjectIds(request.subjects())) {
            return rejected("duplicate subject identifiers make attribution ambiguous for request " + request.id().value()
                    + " evaluated at " + request.context().evaluatedAt() + " with policy reference " + policyName(request)
                    + " against snapshot " + snapshot().snapshotId()
                    + ":" + snapshot().version() + " and engine " + identity().name() + ":" + identity().version());
        }

        EvaluationAttribution attribution = new EvaluationAttribution(request.id(), request.context(), request.policy(),
                snapshot(), identity());
        if (!policy.identity().equals(request.policy())
                || !policy.strategies().equals(Set.of(MatchingStrategy.EXACT_NAME))
                || !compatiblePreparedData(policy)) {
            return outcome(ExecutionStatus.FAILED, ScreeningDecision.UNDETERMINED, attribution, List.of());
        }

        List<SelectedSubject> selected = new ArrayList<>();
        Set<screeninglab.domain.identity.SubjectRole> coveredRoles = new HashSet<>();
        boolean allSelectedHaveNames = true;
        NormalizationMode mode = policy.normalizationMode();
        for (ScreeningSubject subject : request.subjects()) {
            if (!policy.applicableRoles().contains(subject.role())) continue;
            List<RequestName> names = prepareRequestNames(subject.names(), mode);
            if (names.isEmpty()) allSelectedHaveNames = false;
            else coveredRoles.add(subject.role());
            selected.add(new SelectedSubject(subject, names));
        }

        boolean complete = !selected.isEmpty() && allSelectedHaveNames
                && coveredRoles.containsAll(policy.requiredRoles());
        List<ScreeningFinding> findings = evaluateAll(selected, policy);
        if (!complete) return outcome(ExecutionStatus.INCOMPLETE, ScreeningDecision.UNDETERMINED, attribution, findings);
        return findings.isEmpty()
                ? outcome(ExecutionStatus.COMPLETED, ScreeningDecision.NO_FINDING, attribution, findings)
                : outcome(ExecutionStatus.COMPLETED, ScreeningDecision.MATCH, attribution, findings);
    }

    private boolean compatiblePreparedData(CompiledPolicy policy) {
        if (policy.datasets().isEmpty()) return false;
        for (PreparedDataset dataset : policy.datasets()) {
            if (dataset.normalizationMode() != policy.normalizationMode()
                    || !dataset.normalizationVersion().equals(policy.normalizationMode().version())) return false;
        }
        return true;
    }

    private static List<RequestName> prepareRequestNames(List<IdentityName> names, NormalizationMode mode) {
        List<RequestName> prepared = new ArrayList<>(names.size());
        for (IdentityName name : names) {
            if (name.value().isEmpty() || name.value().isBlank()) continue;
            String comparison = mode.normalize(name.value());
            if (!comparison.isEmpty() && !comparison.isBlank()) prepared.add(new RequestName(name, comparison));
        }
        return prepared;
    }

    private static List<ScreeningFinding> evaluateAll(List<SelectedSubject> subjects, CompiledPolicy policy) {
        List<ScreeningFinding> findings = new ArrayList<>();
        for (SelectedSubject subject : subjects) {
            if (subject.names().isEmpty()) continue;
            for (PreparedDataset dataset : policy.datasets()) {
                for (PreparedEntity entity : dataset.entities()) {
                    List<MatchingEvidence> evidence = new ArrayList<>();
                    for (RequestName requestName : subject.names()) {
                        for (PreparedName listedName : entity.names()) {
                            if (requestName.comparison().equals(listedName.comparisonValue())) {
                                evidence.add(new MatchingEvidence(requestName.original(), listedName.original(),
                                        MatchingStrategy.EXACT_NAME));
                            }
                        }
                    }
                    if (!evidence.isEmpty()) findings.add(new ScreeningFinding(subject.subject().id(),
                            entity.original().identity(), evidence));
                }
            }
        }
        return findings;
    }

    private static boolean hasDuplicateSubjectIds(List<ScreeningSubject> subjects) {
        Set<SubjectId> ids = new HashSet<>();
        for (ScreeningSubject subject : subjects) if (!ids.add(subject.id())) return true;
        return false;
    }

    private static ScreeningOutcome rejected(String reason) {
        return outcome(ExecutionStatus.REJECTED, ScreeningDecision.UNDETERMINED,
                new UnavailableAttribution(reason), List.of());
    }

    private static String policyName(ScreeningRequest request) {
        return request.policy().policyId() + ":" + request.policy().version();
    }

    private static ScreeningOutcome outcome(ExecutionStatus status, ScreeningDecision decision,
            OutcomeAttribution attribution, List<ScreeningFinding> findings) {
        return new ScreeningOutcome(status, decision, attribution, findings);
    }

    private record RequestName(IdentityName original, String comparison) { }
    private record SelectedSubject(ScreeningSubject subject, List<RequestName> names) { }
}
