package screeninglab.domain.outcome;

/** Attribution is either complete for an evaluated request or explicitly unavailable. */
public sealed interface OutcomeAttribution permits EvaluationAttribution, UnavailableAttribution {
}
