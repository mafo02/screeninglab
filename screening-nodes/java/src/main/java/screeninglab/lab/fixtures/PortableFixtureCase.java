package screeninglab.lab.fixtures;

import java.util.Objects;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.lab.workload.RequestTruth;

/** One canonical request with independently recorded expected semantics and optional separate truth. */
public record PortableFixtureCase(long ordinal, ScreeningRequest request, ScreeningOutcome expectedOutcome,
        String expectedOutcomeOrigin, RequestTruth identityTruth) {
    public PortableFixtureCase {
        if (ordinal < 0) throw new IllegalArgumentException("ordinal must not be negative");
        Objects.requireNonNull(request, "request");
        Objects.requireNonNull(expectedOutcome, "expectedOutcome");
        Objects.requireNonNull(expectedOutcomeOrigin, "expectedOutcomeOrigin");
        if (!expectedOutcomeOrigin.equals("handcrafted") && !expectedOutcomeOrigin.equals("reference-generated"))
            throw new IllegalArgumentException("unsupported expected outcome origin " + expectedOutcomeOrigin);
    }
}
