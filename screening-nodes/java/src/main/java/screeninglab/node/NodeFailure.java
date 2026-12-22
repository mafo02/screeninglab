package screeninglab.node;

/** Expected transport or local admission failure mapped to a machine-readable HTTP error. */
public final class NodeFailure extends RuntimeException {
    private final int status;
    private final String code;

    public NodeFailure(int status, String code, String message) {
        super(message);
        this.status = status;
        this.code = code;
    }

    public int status() { return status; }
    public String code() { return code; }
}
