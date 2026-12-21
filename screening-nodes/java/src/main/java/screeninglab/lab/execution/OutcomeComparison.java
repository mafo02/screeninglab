package screeninglab.lab.execution;

/** Semantic comparison result. Engine identity is reported separately from semantic equivalence. */
public record OutcomeComparison(boolean equivalent, String firstDifference, String expectedValue, String actualValue,
        String expectedEngine, String actualEngine) {
    public OutcomeComparison {
        if (equivalent && firstDifference != null) throw new IllegalArgumentException("equivalent result has a difference");
        if (!equivalent && (firstDifference == null || firstDifference.isBlank()
                || expectedValue == null || actualValue == null))
            throw new IllegalArgumentException("difference path is required");
    }
}
