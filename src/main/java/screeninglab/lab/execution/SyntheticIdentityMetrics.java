package screeninglab.lab.execution;

/** Pair-level synthetic identity-versus-finding counts for completed evaluations only. */
public record SyntheticIdentityMetrics(boolean available, String unavailableReason,
        long eligiblePairs, long expectedPositivePairs, long observedPositivePairs,
        long truePositives, long falsePositives, long falseNegatives, long trueNegatives,
        long excludedIncomplete, long excludedRejected, long excludedFailed) {
    public SyntheticIdentityMetrics {
        if (eligiblePairs < 0 || expectedPositivePairs < 0 || observedPositivePairs < 0
                || truePositives < 0 || falsePositives < 0 || falseNegatives < 0 || trueNegatives < 0
                || excludedIncomplete < 0 || excludedRejected < 0 || excludedFailed < 0)
            throw new IllegalArgumentException("metric counts must not be negative");
        if (available == (unavailableReason != null)) throw new IllegalArgumentException("availability and reason disagree");
        if (available && Math.addExact(Math.addExact(truePositives, falsePositives),
                Math.addExact(falseNegatives, trueNegatives)) != eligiblePairs)
            throw new IllegalArgumentException("pair confusion counts must reconcile to eligible pairs");
    }

    public String precision() {
        long denominator = Math.addExact(truePositives, falsePositives);
        return available && denominator > 0 ? Double.toString((double) truePositives / denominator) : "undefined";
    }

    public String recall() {
        long denominator = Math.addExact(truePositives, falseNegatives);
        return available && denominator > 0 ? Double.toString((double) truePositives / denominator) : "undefined";
    }
}
