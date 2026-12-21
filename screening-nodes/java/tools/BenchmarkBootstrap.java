import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;

/** JDK-only source launcher: times one Maven package build, then starts the packaged benchmark CLI. */
class BenchmarkBootstrap {
    public static void main(String[] args) throws Exception {
        String repositoryValue = System.getProperty("screeninglab.repository");
        String javaProjectValue = System.getProperty("screeninglab.javaProject");
        String callerValue = System.getProperty("screeninglab.caller");
        if (repositoryValue == null || javaProjectValue == null || callerValue == null) {
            System.err.println("error: benchmark entry point did not supply repository and caller paths");
            System.exit(3);
            return;
        }
        Path repository = Path.of(repositoryValue).toAbsolutePath().normalize();
        Path javaProject = Path.of(javaProjectValue).toAbsolutePath().normalize();
        Path caller = Path.of(callerValue).toAbsolutePath().normalize();
        if (args.length == 1 && (args[0].equals("--help") || args[0].equals("-h"))) {
            System.out.println("ScreeningLab Java benchmark\n"
                    + "Usage: ./bench.sh [--suite <id-or-path>] [--output <directory>] [--fixtures <directory>]\n"
                    + "Defaults to the full reference-v1 suite, benchmarks/fixtures/, and benchmarks/results/.");
            return;
        }

        long start = System.nanoTime();
        Process build = new ProcessBuilder(javaProject.resolve("mvnw").toString(), "-q", "-DskipTests", "package")
                .directory(javaProject.toFile()).inheritIO().start();
        int buildStatus = build.waitFor();
        long buildElapsed = System.nanoTime() - start;
        if (buildStatus != 0) {
            System.err.println("error: Maven package setup failed with exit code " + buildStatus);
            System.exit(3);
            return;
        }

        Path jar = javaProject.resolve("target/screening-lab-0.1.0-SNAPSHOT.jar");
        List<String> command = new ArrayList<>(List.of(Path.of(System.getProperty("java.home"), "bin", "java").toString(),
                "-Dscreeninglab.repository=" + repository,
                "-Dscreeninglab.javaProject=" + javaProject,
                "-Dscreeninglab.caller=" + caller,
                "-Dscreeninglab.buildElapsedNs=" + buildElapsed,
                "-jar", jar.toString(), "--benchmark"));
        for (String argument : args) command.add(argument);
        int status = new ProcessBuilder(command).directory(repository.toFile()).inheritIO().start().waitFor();
        if (status != 0) System.exit(status);
    }
}
