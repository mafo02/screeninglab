package screeninglab.lab.console;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Objects;
import screeninglab.lab.session.LaboratorySession;

/** Plain line-oriented REPL; it does not depend on raw terminal features. */
public final class LaboratoryRepl {
    private final LaboratoryCommands commands;

    public LaboratoryRepl(LaboratorySession session) {
        commands = new LaboratoryCommands(Objects.requireNonNull(session, "session"));
    }

    public int run(InputStream input, PrintStream out, PrintStream err) {
        return run(input, out, err, false);
    }

    public int run(InputStream input, PrintStream out, PrintStream err, boolean showPrompt) {
        Objects.requireNonNull(input, "input");
        Objects.requireNonNull(out, "out");
        Objects.requireNonNull(err, "err");
        out.println("ScreeningLab interactive laboratory. Type 'help' for commands.");
        try (BufferedReader reader = new BufferedReader(new InputStreamReader(input, StandardCharsets.UTF_8))) {
            String line;
            while (true) {
                if (showPrompt) {
                    out.print("lab> ");
                    out.flush();
                }
                line = reader.readLine();
                if (line == null) break;
                List<String> tokens;
                try {
                    tokens = tokenize(line);
                    if (tokens.isEmpty()) continue;
                    LaboratoryCommands.Result result = commands.execute(tokens, false);
                    if (!result.human().isEmpty()) out.println(result.human());
                    if (result.quit()) return 0;
                } catch (IOException | RuntimeException exception) {
                    err.println("error: " + message(exception));
                }
            }
            out.println("Goodbye.");
            return 0;
        } catch (IOException exception) {
            err.println("error: input failure: " + message(exception));
            return 2;
        }
    }

    /** Splits one command line; double quotes group paths, and no shell expansion is performed. */
    public static List<String> tokenize(String line) {
        Objects.requireNonNull(line, "line");
        List<String> tokens = new ArrayList<>();
        StringBuilder token = new StringBuilder();
        boolean quoted = false;
        boolean started = false;
        boolean closedQuote = false;
        for (int i = 0; i < line.length(); i++) {
            char current = line.charAt(i);
            if (current == '\\' && quoted && i + 1 < line.length()
                    && (line.charAt(i + 1) == '"' || line.charAt(i + 1) == '\\')) {
                token.append(line.charAt(++i));
                started = true;
            } else if (current == '"') {
                if (quoted) {
                    quoted = false;
                    closedQuote = true;
                } else {
                    if (started || closedQuote) {
                        throw new IllegalArgumentException("double quotes must enclose a complete argument");
                    }
                    quoted = true;
                    started = true;
                }
            } else if (Character.isWhitespace(current) && !quoted) {
                if (started) {
                    tokens.add(token.toString());
                    token.setLength(0);
                    started = false;
                    closedQuote = false;
                }
            } else {
                if (closedQuote) {
                    throw new IllegalArgumentException("characters after a quoted argument must be separated by whitespace");
                }
                token.append(current);
                started = true;
            }
        }
        if (quoted) throw new IllegalArgumentException("unterminated double-quoted argument");
        if (started) tokens.add(token.toString());
        return List.copyOf(tokens);
    }

    private static String message(Exception exception) {
        String text = exception.getMessage();
        return text == null || text.isBlank() ? exception.getClass().getSimpleName() : text;
    }
}
