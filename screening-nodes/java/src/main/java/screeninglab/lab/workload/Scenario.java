package screeninglab.lab.workload;

/** Primary request construction scenario used for exact workload composition accounting. */
public enum Scenario {
    CLEAN_NEGATIVE,
    EXACT_PRIMARY,
    EXACT_ALIAS,
    CASE_VARIATION,
    IDENTICAL_NAME_COLLISION,
    CROSS_SOURCE_LISTING,
    MULTIPLE_LISTED_SUBJECTS,
    REPEATED_IDENTITY
}
