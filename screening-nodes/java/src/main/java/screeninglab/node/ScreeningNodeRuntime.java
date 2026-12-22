package screeninglab.node;

import java.util.concurrent.atomic.AtomicReference;
import java.util.concurrent.locks.ReentrantLock;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.outcome.ScreeningOutcome;

/** Publishes a single complete immutable prepared value; screening reads it once without the management lock. */
public final class ScreeningNodeRuntime {
    private final ControlSetPreparer preparer;
    private final AtomicReference<PreparedControlSet> selected = new AtomicReference<>();
    private final ReentrantLock management = new ReentrantLock();

    public ScreeningNodeRuntime(ControlSetPreparer preparer) { this.preparer = preparer; }
    public PreparedControlSet selected() { return selected.get(); }

    public boolean prepare(ControlSetReference reference) {
        management.lock();
        try {
            PreparedControlSet existing = selected.get();
            if (existing != null) {
                if (existing.reference().equals(reference)) return true;
                if (existing.reference().sameIdentity(reference))
                    throw new NodeFailure(409, "control_set_reference_conflict", "same Control Set identity has different exact reference fields");
                throw new NodeFailure(409, "prepared_control_set_conflict", "another Control Set is already prepared");
            }
            PreparedControlSet prepared = preparer.prepare(reference);
            selected.set(prepared);
            return false;
        } finally { management.unlock(); }
    }

    public boolean release(ControlSetReference reference) {
        management.lock();
        try {
            PreparedControlSet existing = selected.get();
            if (existing == null) return true;
            if (existing.reference().equals(reference)) { selected.set(null); return false; }
            if (existing.reference().sameIdentity(reference))
                throw new NodeFailure(409, "control_set_reference_conflict", "same Control Set identity has different exact reference fields");
            return true;
        } finally { management.unlock(); }
    }

    public ScreeningOutcome screen(ControlSetReference reference, ScreeningRequest request) {
        PreparedControlSet prepared = selected.get();
        if (prepared == null) throw new NodeFailure(409, "control_set_not_prepared", "requested Control Set is not locally prepared");
        if (!prepared.reference().equals(reference)) {
            String code = prepared.reference().sameIdentity(reference) ? "control_set_reference_conflict" : "control_set_not_prepared";
            throw new NodeFailure(409, code, "requested exact Control Set reference is not locally prepared");
        }
        if (request.subjects().size() > NodeConfiguration.MAX_SUBJECTS_PER_REQUEST)
            throw new NodeFailure(413, "request_too_large", "subject count exceeds node limit");
        return prepared.engine().evaluate(request);
    }
}
