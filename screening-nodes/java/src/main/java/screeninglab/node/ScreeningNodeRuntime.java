package screeninglab.node;

import java.util.concurrent.atomic.AtomicReference;
import java.util.concurrent.locks.ReentrantLock;
import java.util.concurrent.TimeUnit;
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
                if (existing.reference().equals(reference)) {
                    System.out.println("control-set preparation already-ready id=" + reference.id() + " version="
                            + reference.version() + " fingerprint=" + reference.semanticFingerprint());
                    return true;
                }
                if (existing.reference().sameIdentity(reference))
                    throw new NodeFailure(409, "control_set_reference_conflict", "same Control Set identity has different exact reference fields");
                throw new NodeFailure(409, "control_set_incompatible", "another Control Set is already prepared");
            }
            long start = System.nanoTime();
            System.out.println("control-set preparation start id=" + reference.id() + " version="
                    + reference.version() + " fingerprint=" + reference.semanticFingerprint());
            try {
                PreparedControlSet prepared = preparer.prepare(reference);
                selected.set(prepared);
                System.out.println("control-set preparation ready id=" + reference.id() + " version=" + reference.version()
                        + " fingerprint=" + reference.semanticFingerprint() + " elapsedMs=" + elapsedMillis(start));
                return false;
            } catch (RuntimeException failure) {
                String code = failure instanceof NodeFailure nodeFailure ? nodeFailure.code() : "internal_service_error";
                System.err.println("control-set preparation failed id=" + reference.id() + " version=" + reference.version()
                        + " code=" + code + " elapsedMs=" + elapsedMillis(start));
                throw failure;
            }
        } finally { management.unlock(); }
    }

    public boolean release(ControlSetReference reference) {
        management.lock();
        try {
            PreparedControlSet existing = selected.get();
            if (existing == null) {
                logRelease(reference, true);
                return true;
            }
            if (existing.reference().equals(reference)) {
                selected.set(null);
                logRelease(reference, false);
                return false;
            }
            if (existing.reference().sameIdentity(reference)) {
                System.err.println("control-set release failed id=" + reference.id() + " version=" + reference.version()
                        + " code=control_set_reference_conflict");
                throw new NodeFailure(409, "control_set_reference_conflict", "same Control Set identity has different exact reference fields");
            }
            logRelease(reference, true);
            return true;
        } finally { management.unlock(); }
    }

    public ScreeningOutcome screen(ControlSetReference reference, ScreeningRequest request) {
        return screenWithCategory(reference, request).outcome();
    }

    public ScreenResult screenWithCategory(ControlSetReference reference, ScreeningRequest request) {
        PreparedControlSet prepared = acquire(reference);
        if (request.subjects().size() > NodeConfiguration.MAX_SUBJECTS_PER_REQUEST)
            throw new NodeFailure(413, "request_too_large", "subject count exceeds node limit");
        ScreeningOutcome outcome = prepared.engine().evaluate(request);
        String category = null;
        if (outcome.status() == screeninglab.domain.outcome.ExecutionStatus.REJECTED)
            category = ((screeninglab.screening.reference.ReferenceScreeningEngine) prepared.engine()).rejectionCategory(request);
        return new ScreenResult(outcome, category);
    }

    public record ScreenResult(ScreeningOutcome outcome, String rejectionCategory) { }

    PreparedControlSet acquire(ControlSetReference reference) {
        PreparedControlSet prepared = selected.get();
        if (prepared == null) throw new NodeFailure(409, "control_set_not_prepared", "requested Control Set is not locally prepared");
        if (!prepared.reference().equals(reference)) {
            String code = prepared.reference().sameIdentity(reference) ? "control_set_reference_conflict" : "control_set_not_prepared";
            throw new NodeFailure(409, code, "requested exact Control Set reference is not locally prepared");
        }
        return prepared;
    }

    private static long elapsedMillis(long start) { return TimeUnit.NANOSECONDS.toMillis(System.nanoTime() - start); }
    private static void logRelease(ControlSetReference reference, boolean alreadyReleased) {
        System.out.println("control-set release id=" + reference.id() + " version=" + reference.version()
                + " fingerprint=" + reference.semanticFingerprint() + " alreadyReleased=" + alreadyReleased);
    }
}
