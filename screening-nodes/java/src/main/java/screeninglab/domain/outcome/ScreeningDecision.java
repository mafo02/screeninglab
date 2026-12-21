package screeninglab.domain.outcome;

/** Screening conclusion; it is not a payment disposition. */
public enum ScreeningDecision {
    NO_FINDING,
    POTENTIAL_MATCH,
    MATCH,
    UNDETERMINED
}
