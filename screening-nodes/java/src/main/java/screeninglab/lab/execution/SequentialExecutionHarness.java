package screeninglab.lab.execution;

import java.io.IOException;
import java.util.EnumMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Set;
import screeninglab.domain.outcome.ExecutionStatus;
import screeninglab.domain.outcome.ScreeningDecision;
import screeninglab.domain.outcome.ScreeningFinding;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.fingerprint.CanonicalSanctionsFingerprint;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsDataset;
import screeninglab.lab.workload.GeneratedRequest;
import screeninglab.lab.workload.RequestTruth;
import screeninglab.lab.workload.SubjectTruth;
import screeninglab.lab.workload.SyntheticWorkload;
import screeninglab.prepared.CompiledPolicy;
import screeninglab.prepared.CompiledSnapshot;
import screeninglab.screening.ScreeningEngine;

/** Straightforward ordered run over a random-access synthetic workload. */
public final class SequentialExecutionHarness {
    public static final int DEFAULT_MISMATCH_EXAMPLES = 20;

    public RunSummary execute(ScreeningEngine engine, CompiledSnapshot snapshot, SyntheticWorkload workload,
            long start, long count, OutcomeSink sink) {
        Objects.requireNonNull(engine, "engine");
        Objects.requireNonNull(snapshot, "snapshot");
        Objects.requireNonNull(workload, "workload");
        Objects.requireNonNull(sink, "sink");
        validate(engine, snapshot, workload, start, count);
        CompiledPolicy policy = snapshot.policies().get(workload.configuration().policy());
        Metrics metrics = new Metrics();
        EnumMap<ExecutionStatus, Long> statuses = new EnumMap<>(ExecutionStatus.class);
        EnumMap<ScreeningDecision, Long> decisions = new EnumMap<>(ScreeningDecision.class);
        for (ExecutionStatus status : ExecutionStatus.values()) statuses.put(status, 0L);
        for (ScreeningDecision decision : ScreeningDecision.values()) decisions.put(decision, 0L);
        long attempted = 0;
        long completed = 0;
        long end = Math.addExact(start, count);
        for (long ordinal = start; ordinal < end; ordinal++) {
            attempted = Math.addExact(attempted, 1);
            try {
                GeneratedRequest generated = workload.requestAt(ordinal);
                ScreeningOutcome outcome = Objects.requireNonNull(engine.evaluate(generated.request()),
                        "screening engine returned null outcome");
                statuses.merge(outcome.status(), 1L, Math::addExact);
                decisions.merge(outcome.decision(), 1L, Math::addExact);
                completed = Math.addExact(completed, 1);
                metrics.accept(outcome, generated.truth(), generated.request(), policy);
                sink.accept(ordinal, outcome);
            } catch (Exception exception) {
                RunSummary partial = summary(engine, snapshot, workload, start, count, attempted, completed,
                        false, statuses, decisions, metrics.result());
                throw new RunAbortedException(ordinal, partial, exception);
            }
        }
        return summary(engine, snapshot, workload, start, count, attempted, completed,
                true, statuses, decisions, metrics.result());
    }

    private static void validate(ScreeningEngine engine, CompiledSnapshot snapshot,
            SyntheticWorkload workload, long start, long count) {
        SnapshotIdentity identity = snapshot.manifest().identity();
        if (!engine.snapshot().equals(identity)) throw new IllegalArgumentException("engine snapshot does not match supplied snapshot");
        if (start < 0) throw new IllegalArgumentException("start ordinal must be zero or greater");
        if (count <= 0) throw new IllegalArgumentException("count must be positive");
        long end;
        try { end = Math.addExact(start, count); }
        catch (ArithmeticException exception) { throw new IllegalArgumentException("ordinal range overflows", exception); }
        if (end > workload.size()) throw new IndexOutOfBoundsException(
                "request range [" + start + ", " + end + ") exceeds workload size " + workload.size());
        CompiledPolicy policy = snapshot.policies().get(workload.configuration().policy());
        if (policy == null) throw new IllegalArgumentException("workload policy is not present in the compiled snapshot: "
                + workload.configuration().policy().policyId() + ":" + workload.configuration().policy().version());
        SyntheticSanctionsDataset dataset = workload.dataset();
        boolean selected = policy.datasets().stream().anyMatch(d -> d.identity().equals(dataset.canonicalDataset().identity())
                && d.contentFingerprint().equals(CanonicalSanctionsFingerprint.semanticContentFingerprint(dataset.canonicalDataset())));
        if (!selected) throw new IllegalArgumentException("workload dataset is not selected by the exact workload policy");
    }

    private static RunSummary summary(ScreeningEngine engine, CompiledSnapshot snapshot, SyntheticWorkload workload,
            long start, long count, long attempted, long completed, boolean runComplete,
            Map<ExecutionStatus, Long> statuses, Map<ScreeningDecision, Long> decisions,
            SyntheticIdentityMetrics metrics) {
        return new RunSummary(engine.identity().name() + ":" + engine.identity().version(),
                snapshot.manifest().identity(), snapshot.manifest().semanticFingerprint(), workload.configuration().policy(),
                workload.configurationFingerprint(), start, count, attempted, completed, runComplete,
                statuses, decisions, metrics);
    }

    private record Pair(screeninglab.domain.identity.SubjectId subject, SourceIdentity source) { }

    private static final class Metrics {
        private long eligible;
        private long expected;
        private long observed;
        private long tp;
        private long fp;
        private long fn;
        private long tn;
        private long excludedIncomplete;
        private long excludedRejected;
        private long excludedFailed;
        private String unavailable;

        void accept(ScreeningOutcome outcome, RequestTruth truth,
                screeninglab.domain.input.ScreeningRequest request, CompiledPolicy policy) {
            switch (outcome.status()) {
                case INCOMPLETE -> { excludedIncomplete = Math.addExact(excludedIncomplete, 1); return; }
                case REJECTED -> { excludedRejected = Math.addExact(excludedRejected, 1); return; }
                case FAILED -> { excludedFailed = Math.addExact(excludedFailed, 1); return; }
                case COMPLETED -> { }
            }
            if (!truth.requestId().equals(request.id())) { unavailable = "truth request ID does not match canonical request"; return; }
            List<screeninglab.domain.input.ScreeningSubject> selectedSubjects = request.subjects().stream()
                    .filter(s -> policy.applicableRoles().contains(s.role())).toList();
            List<SourceIdentity> sources = policy.datasets().stream().flatMap(d -> d.entities().stream())
                    .map(e -> e.original().identity()).toList();
            if (policy.datasets().size() != 1 || !policy.datasets().getFirst().identity().equals(truth.datasetIdentity())) {
                unavailable = "synthetic identity truth covers one dataset but policy selects a different dataset set";
                return;
            }
            Set<screeninglab.domain.identity.SubjectId> selectedIds = selectedSubjects.stream()
                    .map(screeninglab.domain.input.ScreeningSubject::id).collect(java.util.stream.Collectors.toSet());
            Set<SourceIdentity> selectedSources = Set.copyOf(sources);
            long evaluationEligible = Math.multiplyExact((long) selectedIds.size(), selectedSources.size());
            eligible = Math.addExact(eligible, evaluationEligible);
            Set<Pair> truthPairs = new HashSet<>();
            for (SubjectTruth subjectTruth : truth.subjects()) {
                if (!selectedIds.contains(subjectTruth.subjectId())) continue;
                for (SourceIdentity source : subjectTruth.sourceIdentities()) {
                    Pair pair = new Pair(subjectTruth.subjectId(), source);
                    if (selectedSources.contains(source)) truthPairs.add(pair);
                }
            }
            Set<Pair> observedPairs = new HashSet<>();
            for (ScreeningFinding finding : outcome.findings()) {
                Pair pair = new Pair(finding.subjectId(), finding.listedEntity());
                if (selectedIds.contains(pair.subject()) && selectedSources.contains(pair.source())) observedPairs.add(pair);
            }
            Set<Pair> allPositive = new HashSet<>(truthPairs);
            allPositive.addAll(observedPairs);
            expected = Math.addExact(expected, truthPairs.size());
            observed = Math.addExact(observed, observedPairs.size());
            for (Pair pair : allPositive) {
                if (truthPairs.contains(pair) && observedPairs.contains(pair)) tp = Math.addExact(tp, 1);
                else if (observedPairs.contains(pair)) fp = Math.addExact(fp, 1);
                else fn = Math.addExact(fn, 1);
            }
            tn = Math.addExact(tn, Math.subtractExact(evaluationEligible, allPositive.size()));
        }

        SyntheticIdentityMetrics result() {
            if (unavailable != null) return new SyntheticIdentityMetrics(false, unavailable,
                    0, 0, 0, 0, 0, 0, 0, excludedIncomplete, excludedRejected, excludedFailed);
            return new SyntheticIdentityMetrics(true, null, eligible, expected, observed,
                    tp, fp, fn, tn, excludedIncomplete, excludedRejected, excludedFailed);
        }
    }
}
