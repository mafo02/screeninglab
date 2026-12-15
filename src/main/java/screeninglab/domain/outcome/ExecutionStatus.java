package screeninglab.domain.outcome;

/** Completeness or admission state, separate from the screening decision. */
public enum ExecutionStatus {
    COMPLETED,
    INCOMPLETE,
    FAILED,
    REJECTED
}
