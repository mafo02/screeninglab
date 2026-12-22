package screeninglab.node;

import java.util.Objects;
import screeninglab.screening.ScreeningEngine;

/** One fully constructed immutable selectable reference and its snapshot-bound engine. */
public record PreparedControlSet(ControlSetReference reference, ScreeningEngine engine) {
    public PreparedControlSet {
        Objects.requireNonNull(reference, "reference");
        Objects.requireNonNull(engine, "engine");
        if (!engine.snapshot().snapshotId().equals(reference.id()) || !engine.snapshot().version().equals(reference.version()))
            throw new IllegalArgumentException("prepared engine snapshot identity differs from Control Set reference");
    }
}
