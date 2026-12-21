package screeninglab.lab.execution;

import java.util.List;
import screeninglab.domain.outcome.EvaluationAttribution;
import screeninglab.domain.outcome.OutcomeAttribution;
import screeninglab.domain.outcome.ScreeningFinding;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.domain.outcome.UnavailableAttribution;

/** Compares portable outcome semantics and reports implementation-specific engine attribution separately. */
public final class ScreeningOutcomeComparator {
    private ScreeningOutcomeComparator() { }

    public static OutcomeComparison compare(ScreeningOutcome expected, ScreeningOutcome actual) {
        String expectedEngine = engine(expected.attribution());
        String actualEngine = engine(actual.attribution());
        String[] difference = firstDifference(expected, actual);
        return new OutcomeComparison(difference == null, difference == null ? null : difference[0],
                difference == null ? null : difference[1], difference == null ? null : difference[2], expectedEngine, actualEngine);
    }

    private static String[] firstDifference(ScreeningOutcome e, ScreeningOutcome a) {
        if (e.status() != a.status()) return diff("$.status", e.status(), a.status());
        if (e.decision() != a.decision()) return diff("$.decision", e.decision(), a.decision());
        OutcomeAttribution ea = e.attribution(), aa = a.attribution();
        if (ea.getClass() != aa.getClass()) return diff("$.attribution.kind", ea.getClass().getSimpleName(), aa.getClass().getSimpleName());
        if (ea instanceof EvaluationAttribution x && aa instanceof EvaluationAttribution y) {
            if (!x.requestId().equals(y.requestId())) return diff("$.attribution.requestId", x.requestId(), y.requestId());
            if (!x.context().equals(y.context())) return diff("$.attribution.context", x.context(), y.context());
            if (!x.policy().equals(y.policy())) return diff("$.attribution.policy", x.policy(), y.policy());
            if (!x.snapshot().equals(y.snapshot())) return diff("$.attribution.snapshot", x.snapshot(), y.snapshot());
        }
        if (ea instanceof UnavailableAttribution x && aa instanceof UnavailableAttribution y) {
            String expectedReason = reasonCategory(x.reason());
            String actualReason = reasonCategory(y.reason());
            if (!expectedReason.equals(actualReason)) return diff("$.attribution.reasonCategory", expectedReason, actualReason);
        }
        List<ScreeningFinding> ef = e.findings(), af = a.findings();
        if (ef.size() != af.size()) return diff("$.findings.length", ef.size(), af.size());
        for (int i = 0; i < ef.size(); i++) {
            ScreeningFinding x = ef.get(i), y = af.get(i);
            String p = "$.findings[" + i + "]";
            if (!x.subjectId().equals(y.subjectId())) return diff(p + ".subjectId", x.subjectId(), y.subjectId());
            if (!x.listedEntity().equals(y.listedEntity())) return diff(p + ".sourceIdentity", x.listedEntity(), y.listedEntity());
            if (x.evidence().size() != y.evidence().size()) return diff(p + ".evidence.length", x.evidence().size(), y.evidence().size());
            for (int j = 0; j < x.evidence().size(); j++) {
                var xe = x.evidence().get(j);
                var ye = y.evidence().get(j);
                String ep = p + ".evidence[" + j + "]";
                if (!xe.subjectName().equals(ye.subjectName())) return diff(ep + ".subjectName", xe.subjectName(), ye.subjectName());
                if (!xe.listedName().equals(ye.listedName())) return diff(ep + ".listedName", xe.listedName(), ye.listedName());
                if (xe.strategy() != ye.strategy()) return diff(ep + ".strategy", xe.strategy(), ye.strategy());
            }
        }
        return null;
    }

    private static String[] diff(String path, Object expected, Object actual) {
        return new String[] { path, String.valueOf(expected), String.valueOf(actual) };
    }

    private static String reasonCategory(String reason) {
        String normalized = reason.toLowerCase(java.util.Locale.ROOT);
        if (normalized.startsWith("unknown policy")) return "unknown_policy";
        if (normalized.startsWith("duplicate subject")) return "duplicate_subject_identifiers";
        return normalized;
    }

    private static String engine(OutcomeAttribution attribution) {
        if (!(attribution instanceof EvaluationAttribution evaluation)) return null;
        return evaluation.engine().name() + ":" + evaluation.engine().version();
    }
}
