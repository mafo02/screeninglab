package screeninglab.domain.input;

import java.time.Instant;
import java.util.Objects;

/** Explicit, reproducible context for an evaluation. */
public record EvaluationContext(Instant evaluatedAt) {
    public EvaluationContext {
        Objects.requireNonNull(evaluatedAt, "evaluatedAt");
    }
}
