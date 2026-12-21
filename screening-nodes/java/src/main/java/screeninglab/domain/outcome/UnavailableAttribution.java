package screeninglab.domain.outcome;

import java.util.Objects;

/** Explains why request, context, policy, snapshot and engine attribution is unavailable. */
public record UnavailableAttribution(String reason) implements OutcomeAttribution {
    public UnavailableAttribution {
        Objects.requireNonNull(reason, "reason");
        if (reason.isBlank()) {
            throw new IllegalArgumentException("reason must not be blank");
        }
    }
}
