package screeninglab.lab.execution;

/** Unexpected evaluation or sink failure; includes a non-complete partial summary. */
public final class RunAbortedException extends RuntimeException {
    private final long ordinal;
    private final RunSummary partialSummary;

    public RunAbortedException(long ordinal, RunSummary partialSummary, Throwable cause) {
        super("run aborted at request ordinal " + ordinal + " after " + partialSummary.completedCount()
                + " completed outcomes: " + cause.getClass().getSimpleName() + ": " + cause.getMessage(), cause);
        this.ordinal = ordinal;
        this.partialSummary = partialSummary;
    }

    public long ordinal() { return ordinal; }
    public RunSummary partialSummary() { return partialSummary; }
}
