package screeninglab.lab.fixtures;

import java.util.List;

public record FixtureVerificationSummary(boolean successful, long casesVerified, long mismatchCount,
        long engineAttributionDifferences, long handcraftedCases, long referenceGeneratedCases,
        List<FixtureMismatch> mismatchExamples) {
    public FixtureVerificationSummary { mismatchExamples = List.copyOf(mismatchExamples); }
}
