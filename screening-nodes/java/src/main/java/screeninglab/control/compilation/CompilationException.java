package screeninglab.control.compilation;

import java.util.List;

/** Accumulated configuration diagnostics from a rejected compilation. */
public final class CompilationException extends IllegalArgumentException {
    private final List<String> diagnostics;
    public CompilationException(List<String> diagnostics) {
        super(String.join("; ", diagnostics));
        this.diagnostics = List.copyOf(diagnostics);
    }
    public List<String> diagnostics() { return diagnostics; }
}
