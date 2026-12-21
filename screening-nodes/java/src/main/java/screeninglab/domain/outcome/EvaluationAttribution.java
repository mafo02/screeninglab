package screeninglab.domain.outcome;

import java.util.Objects;
import screeninglab.domain.identity.EngineIdentity;
import screeninglab.domain.input.EvaluationContext;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.input.RequestId;
import screeninglab.domain.snapshot.SnapshotIdentity;

/** Complete attribution required once a request has been evaluated. */
public record EvaluationAttribution(
        RequestId requestId,
        EvaluationContext context,
        PolicyReference policy,
        SnapshotIdentity snapshot,
        EngineIdentity engine) implements OutcomeAttribution {
    public EvaluationAttribution {
        Objects.requireNonNull(requestId, "requestId");
        Objects.requireNonNull(context, "context");
        Objects.requireNonNull(policy, "policy");
        Objects.requireNonNull(snapshot, "snapshot");
        Objects.requireNonNull(engine, "engine");
    }
}
