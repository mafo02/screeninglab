package screeninglab;

import java.io.IOException;
import java.io.InputStream;
import java.io.PrintStream;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import screeninglab.lab.console.LaboratoryCommands;
import screeninglab.lab.console.LaboratoryCommands.Result;
import screeninglab.lab.console.LaboratoryRepl;
import screeninglab.lab.session.LaboratoryConfigFile;
import screeninglab.lab.session.LaboratorySession;

/** Composition root for the shared interactive and headless laboratory. */
public final class Main {
    private Main() {
    }

    public static void main(String[] args) {
        if (args.length > 0 && args[0].equals("node")) {
            try {
                screeninglab.node.NodeMain.run(java.util.Arrays.copyOfRange(args, 1, args.length));
            } catch (IllegalArgumentException | IllegalStateException exception) {
                System.err.println("error: " + message(exception));
                System.exit(2);
            }
            return;
        }
        if (args.length > 0 && args[0].equals("--benchmark")) {
            screeninglab.lab.benchmark.BenchmarkMain.main(java.util.Arrays.copyOfRange(args, 1, args.length));
            return;
        }
        int status = run(args, System.in, System.out, System.err);
        if (status != 0) System.exit(status);
    }

    public static int run(String[] args, InputStream input, PrintStream out, PrintStream err) {
        if (args.length == 1 && (args[0].equals("--help") || args[0].equals("-h"))) {
            out.println(usage());
            return 0;
        }
        boolean json = false;
        Path configPath = null;
        int position = 0;
        while (position < args.length) {
            String option = args[position];
            if (option.equals("--json")) {
                json = true;
                position++;
            } else if (option.equals("--config")) {
                if (position + 1 >= args.length) {
                    err.println("error: --config requires a file path");
                    return 2;
                }
                configPath = Path.of(args[position + 1]);
                position += 2;
            } else {
                break;
            }
        }
        LaboratorySession session = new LaboratorySession();
        if (configPath != null) {
            try {
                session.setConfiguration(LaboratoryConfigFile.read(configPath));
            } catch (IOException | RuntimeException exception) {
                err.println("error: cannot load configuration: " + message(exception));
                return 2;
            }
        }
        if (position == args.length) {
            return new LaboratoryRepl(session).run(input, out, err, System.console() != null);
        }
        if (args[position].equals("--help") || args[position].equals("-h")) {
            out.println(usage());
            return 0;
        }
        List<String> command = new ArrayList<>();
        for (int i = position; i < args.length; i++) command.add(args[i]);
        try {
            LaboratoryCommands commands = new LaboratoryCommands(session);
            commands.prepareHeadless(command);
            Result result = commands.execute(command, json);
            out.println(result.rendered(json));
            return result.exitCode();
        } catch (IOException | RuntimeException exception) {
            err.println("error: " + message(exception));
            return 2;
        }
    }

    public static String usage() {
        return "ScreeningLab interactive laboratory\n"
                + "Usage: java -jar screening-lab-0.1.0-SNAPSHOT.jar [--config FILE] [--json] COMMAND [ARGS...]\n"
                + "       java -jar screening-lab-0.1.0-SNAPSHOT.jar   (start the REPL)\n\n"
                + "       java -jar screening-lab-0.1.0-SNAPSHOT.jar node [node options] (start the standalone HTTP Screening Node)\n\n"
                + LaboratoryCommands.helpText("") + "\n\n"
                + "Headless screen, run and fixture export commands prepare their required values in this process.\n"
                + "Use --json for screeninglab-json-v1 structured output. See README and the portable fixture contract for the full command guide.";
    }

    private static String message(Exception exception) {
        String text = exception.getMessage();
        return text == null || text.isBlank() ? exception.getClass().getSimpleName() : text;
    }
}
