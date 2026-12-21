package screeninglab.lab.benchmark;

import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;

/** Entrypoint shared by the operator launcher, materializer and fresh JVM workers. */
public final class BenchmarkMain {
    private BenchmarkMain() { }

    public static void main(String[] args) {
        int status;
        try {
            Path repository = Path.of(System.getProperty("screeninglab.repository", ".")).toAbsolutePath().normalize();
            Path caller = Path.of(System.getProperty("screeninglab.caller", ".")).toAbsolutePath().normalize();
            long buildElapsed = Long.parseLong(System.getProperty("screeninglab.buildElapsedNs", "0"));
            if (args.length > 0 && args[0].equals("--materialize"))
                status = materialize(args, repository, caller);
            else if (args.length > 0 && args[0].equals("--worker"))
                status = BenchmarkWorker.run(List.of(args).subList(1, args.length));
            else status = BenchmarkLauncher.run(args, repository, caller, buildElapsed);
        } catch (IllegalArgumentException exception) {
            System.err.println("error: " + message(exception));
            status = 2;
        } catch (Exception exception) {
            System.err.println("error: " + message(exception));
            status = 4;
        }
        if (status != 0) System.exit(status);
    }

    private static int materialize(String[] args, Path repository, Path caller) throws Exception {
        Path fixtures = repository.resolve("benchmarks/fixtures");
        Path suiteOutput = repository.resolve("benchmarks/suites");
        Path archive = caller.resolve("screeninglab-benchmark-corpus-v2.zip");
        List<String> suiteFiles = new ArrayList<>();
        for (int i = 1; i < args.length; i++) {
            switch (args[i]) {
                case "--fixtures" -> fixtures = resolve(caller, value(args, ++i, "--fixtures"));
                case "--suite-output" -> suiteOutput = resolve(caller, value(args, ++i, "--suite-output"));
                case "--archive" -> archive = resolve(caller, value(args, ++i, "--archive"));
                case "--suite" -> {
                    String suite = value(args, ++i, "--suite");
                    suiteFiles.add(suite.endsWith(".json") ? suite : suite + ".json");
                }
                case "--help", "-h" -> { System.out.println(materializeUsage()); return 0; }
                default -> throw new IllegalArgumentException("unknown materializer argument: " + args[i]);
            }
        }
        if (suiteFiles.isEmpty()) suiteFiles = List.of("smoke-v1.json", "reference-v1.json");
        var result = new BenchmarkCorpusMaterializer().materialize(repository, fixtures, suiteOutput, archive, suiteFiles);
        for (String summary : result.workloadSummaries()) System.out.println(summary);
        result.suiteHashes().forEach((name, hash) -> System.out.println("suite " + name + " sha256=" + hash));
        System.out.println("corpus archive=" + result.archive());
        System.out.println("corpus archive sha256=" + result.archiveSha256());
        System.out.println("external retention was not configured; archive remains local");
        return 0;
    }

    private static String value(String[] args, int position, String option) {
        if (position >= args.length) throw new IllegalArgumentException(option + " requires a value");
        return args[position];
    }

    private static Path resolve(Path caller, String value) {
        Path path = Path.of(value);
        return (path.isAbsolute() ? path : caller.resolve(path)).normalize();
    }

    public static String usage() {
        return "ScreeningLab Java benchmark\n"
                + "Usage: ./bench.sh [--suite <id-or-path>] [--output <directory>] [--fixtures <directory>]\n"
                + "Defaults to the full reference-v1 suite, benchmarks/fixtures/, and benchmarks/results/.";
    }

    public static String materializeUsage() {
        return "Usage: ./tools/materialize-benchmark-corpus.sh [--suite smoke-v1|reference-v1] [--fixtures DIR] [--suite-output DIR] [--archive FILE]";
    }

    private static String message(Exception exception) {
        String text = exception.getMessage();
        return text == null || text.isBlank() ? exception.getClass().getSimpleName() : text;
    }
}
