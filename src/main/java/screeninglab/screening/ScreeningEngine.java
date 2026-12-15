package screeninglab.screening;

import screeninglab.domain.identity.EngineIdentity;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.domain.snapshot.SnapshotIdentity;

/** Synchronous contract for an engine prepared against one immutable snapshot. */
public interface ScreeningEngine {
    EngineIdentity identity();

    SnapshotIdentity snapshot();

    ScreeningOutcome evaluate(ScreeningRequest request);
}
