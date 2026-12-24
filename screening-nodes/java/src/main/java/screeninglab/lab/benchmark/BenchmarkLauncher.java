package screeninglab.lab.benchmark;

import java.io.BufferedReader;
import java.io.IOException;
import java.math.BigDecimal;
import java.math.MathContext;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.Instant;
import java.time.ZoneOffset;
import java.time.format.DateTimeFormatter;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.HexFormat;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.UUID;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.domain.input.PolicyReference;
import screeninglab.lab.fixtures.FixtureJson;
import screeninglab.lab.fixtures.PortableFixtureBundle;
import screeninglab.lab.fixtures.PortableFixtureCodec;
import screeninglab.lab.fixtures.PortableFixtureVerifier;

/** Small control-plane launcher for suite validation, fresh JVMs and report publication. */
final class BenchmarkLauncher {
    private static final String REPORT_SCHEMA = "screeninglab-benchmark-report-v1";
    private static final String PROTOCOL = "screeninglab-benchmark-protocol-v1";
    private static final String COMPATIBLE_SUITE_SHA256 = "1c126a7d2daf9685a14a2426e6e176ffed521fb28a094af7292cdfcd5ec3c1ee";
    private static final DateTimeFormatter RUN_ID_TIME = DateTimeFormatter.ofPattern("yyyyMMdd'T'HHmmssSSS'Z'").withZone(ZoneOffset.UTC);

    private BenchmarkLauncher() { }

    static int run(String[] arguments, Path repository, Path caller, long buildElapsedNs) {
        try {
            Options options = Options.parse(arguments, repository, caller);
            if (options.help()) { System.out.println(screeninglab.lab.benchmark.BenchmarkMain.usage()); return 0; }
            LoadedSuite suite;
            try { suite = loadSuite(options.suite(), repository, options.fixtures()); }
            catch (IOException exception) { throw new IllegalArgumentException("cannot read suite or fixtures: " + message(exception), exception); }
            return execute(suite, options, repository, buildElapsedNs);
        } catch (IllegalArgumentException exception) {
            System.err.println("error: " + message(exception));
            return 2;
        } catch (Exception exception) {
            System.err.println("error: " + message(exception));
            return 4;
        }
    }

    private static Path javaProject(Path repository) {
        return Path.of(System.getProperty("screeninglab.javaProject", repository.toString())).toAbsolutePath().normalize();
    }

    private static LoadedSuite loadSuite(Path suitePath, Path repository, Path fixtureRoot) throws IOException {
        requireRegularNoSymlinks(suitePath, "suite file");
        byte[] suiteBytes = Files.readAllBytes(suitePath);
        Map<String, Object> suite = object(FixtureJson.parse(new String(suiteBytes, StandardCharsets.UTF_8)), "suite");
        if (!"screeninglab-benchmark-suite-v1".equals(text(suite.get("schema_version"), "suite.schema_version")))
            throw new IllegalArgumentException("unsupported benchmark suite schema version");
        if (!PROTOCOL.equals(text(suite.get("protocol_version"), "suite.protocol_version")))
            throw new IllegalArgumentException("unsupported benchmark protocol version");
        String suiteId = text(suite.get("suite_id"), "suite.suite_id");
        String suiteVersion = text(suite.get("suite_version"), "suite.suite_version");
        if (!"published".equals(text(suite.get("status"), "suite.status"))
                || !("2".equals(suiteVersion) || ("m2-compatible-v1".equals(suiteId) && "1".equals(suiteVersion))))
            throw new IllegalArgumentException("draft or unsupported suite version cannot be measured");
        String suiteHash = sha256(suiteBytes);
        if ("m2-compatible-v1".equals(suiteId) && !COMPATIBLE_SUITE_SHA256.equals(suiteHash))
            throw new IllegalArgumentException("compatible suite bytes differ from the approved version 1 definition");
        Map<String, Object> defaults = object(suite.get("default_execution"), "suite.default_execution");
        validateExecution(defaults, "suite.default_execution");
        List<LoadedWorkload> workloads = new ArrayList<>();
        for (Object rawWorkload : array(suite.get("workloads"), "suite.workloads")) {
            Map<String, Object> workload = object(rawWorkload, "workload");
            String id = text(workload.get("workload_id"), "workload.workload_id");
            Map<String, Object> execution = object(workload.get("execution"), id + ".execution");
            validateExecution(execution, id + ".execution");
            Map<String, Object> fixture = object(workload.get("fixture"), id + ".fixture");
            if (!"resolved".equals(text(fixture.get("state"), id + ".fixture.state")))
                throw new IllegalArgumentException(id + " has an unresolved fixture");
            Path fixturePath = resolveLocator(object(fixture.get("locator"), id + ".fixture.locator"), fixtureRoot, repository);
            PortableFixtureBundle bundle = readAndVerifyBundle(fixturePath,
                    text(fixture.get("manifest_sha256"), id + ".fixture.manifest_sha256"),
                    object(fixture.get("payload_sha256"), id + ".fixture.payload_sha256"));
            Map<String, Object> snapshot = object(fixture.get("snapshot"), id + ".fixture.snapshot");
            if (!bundle.snapshot().snapshotId().equals(text(snapshot.get("id"), id + ".fixture.snapshot.id"))
                    || !bundle.snapshot().version().equals(text(snapshot.get("version"), id + ".fixture.snapshot.version"))
                    || !bundle.semanticFingerprint().equals(text(snapshot.get("semantic_fingerprint"), id + ".fixture.snapshot.semantic_fingerprint")))
                throw new IllegalArgumentException(id + " snapshot identity/fingerprint disagrees with suite");
            Map<String, Object> range = object(workload.get("case_range"), id + ".case_range");
            if (integer(range.get("start"), id + ".case_range.start") != bundle.startOrdinal()
                    || integer(range.get("count"), id + ".case_range.count") != bundle.caseCount())
                throw new IllegalArgumentException(id + " case range disagrees with fixture manifest");
            List<Path> conformance = new ArrayList<>();
            for (Object rawConformance : array(workload.get("conformance_fixtures"), id + ".conformance_fixtures")) {
                Map<String, Object> item = object(rawConformance, id + ".conformance_fixture");
                Path path = resolveLocator(object(item.get("locator"), id + ".conformance_fixture.locator"), fixtureRoot, repository);
                PortableFixtureBundle conformanceBundle = readAndVerifyBundle(path,
                        text(item.get("manifest_sha256"), id + ".conformance_fixture.manifest_sha256"),
                        object(item.get("payload_sha256"), id + ".conformance_fixture.payload_sha256"));
                Map<String, Object> conformanceRange = object(item.get("case_range"), "conformance case_range");
                if (conformanceBundle.startOrdinal() != integer(conformanceRange.get("start"), "conformance start")
                        || conformanceBundle.caseCount() != integer(conformanceRange.get("count"), "conformance count"))
                    throw new IllegalArgumentException(id + " conformance fixture range disagrees with its manifest");
                conformance.add(path);
            }
            if (conformance.isEmpty()) throw new IllegalArgumentException(id + " has no independent conformance fixture");
            validateWorkloadDefinition(workload, bundle, id);
            workloads.add(new LoadedWorkload(workload, fixturePath, bundle, List.copyOf(conformance)));
        }
        if (workloads.isEmpty()) throw new IllegalArgumentException("suite has no workloads");
        if (!text(suite.get("suite_id"), "suite.suite_id").equals(suitePath.getFileName().toString().replace(".json", ""))) {
            // Explicitly named suite files may use any local name; the report records the declared ID.
        }
        return new LoadedSuite(suitePath, suiteBytes, suiteHash, suite, List.copyOf(workloads));
    }

    private static String sha256(byte[] bytes) {
        try { return HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(bytes)); }
        catch (NoSuchAlgorithmException impossible) { throw new IllegalStateException("SHA-256 unavailable", impossible); }
    }

    private static PortableFixtureBundle readAndVerifyBundle(Path path, String manifestHash,
            Map<String, Object> expectedPayloadHashes) throws IOException {
        String actualManifest = PortableFixtureCodec.sha256(path.resolve("manifest.json"));
        if (!actualManifest.equals(manifestHash)) throw new IllegalArgumentException("manifest SHA-256 does not match suite for " + path);
        for (String file : List.of("datasets.json", "policies.json", "cases.jsonl"))
            if (!PortableFixtureCodec.sha256(path.resolve(file)).equals(text(expectedPayloadHashes.get(file), "payload hash " + file)))
                throw new IllegalArgumentException(file + " SHA-256 does not match suite for " + path);
        return PortableFixtureCodec.readBundle(path);
    }

    private static void validateWorkloadDefinition(Map<String, Object> workload, PortableFixtureBundle bundle, String id) {
        Map<String, Object> definition = object(workload.get("definition"), id + ".definition");
        Map<String, Object> dataset = object(definition.get("dataset"), id + ".dataset");
        Map<String, Object> request = object(definition.get("request"), id + ".request");
        int records = bundle.datasets().stream().mapToInt(d -> d.entities().size()).sum();
        int names = bundle.datasets().stream().flatMap(d -> d.entities().stream()).mapToInt(e -> e.names().size()).sum();
        if (records != integer(dataset.get("source_record_count"), id + ".source_record_count"))
            throw new IllegalArgumentException(id + " source record count disagrees with suite");
        if (names != Math.multiplyExact(records, integer(dataset.get("name_occurrences_per_record"), id + ".name_occurrences_per_record")))
            throw new IllegalArgumentException(id + " searchable name occurrence count disagrees with suite");
        if (bundle.caseCount() != integer(request.get("request_count"), id + ".request_count"))
            throw new IllegalArgumentException(id + " request count disagrees with suite");
        PolicyReference policy = new PolicyReference(text(object(request.get("policy"), id + ".policy").get("id"), "policy.id"),
                text(object(request.get("policy"), id + ".policy").get("version"), "policy.version"));
        if (bundle.policies().stream().noneMatch(value -> value.identity().equals(policy)))
            throw new IllegalArgumentException(id + " policy reference is absent from fixture");
        if (bundle.policies().size() != 1 || bundle.datasets().size() != 1)
            throw new IllegalArgumentException(id + " v1 benchmark workloads require one exact policy and one dataset");
        if (!bundle.policies().getFirst().datasets().equals(List.of(bundle.datasets().getFirst().identity())))
            throw new IllegalArgumentException(id + " policy dataset does not identify the fixture dataset");
        Map<String, Object> normalization = object(request.get("normalization"), id + ".normalization");
        if (!bundle.policies().getFirst().normalizationMode().name().equals(text(normalization.get("id"), "normalization.id"))
                || !bundle.policies().getFirst().normalizationMode().version().equals(text(normalization.get("version"), "normalization.version")))
            throw new IllegalArgumentException(id + " policy normalization disagrees with suite");
    }

    private static void validateExecution(Map<String, Object> execution, String path) {
        if (integer(execution.get("worker_count"), path + ".worker_count") != 1
                || !"closed-loop-sequential-v1".equals(text(execution.get("execution_model"), path + ".execution_model"))
                || !"ascending-ordinal".equals(text(execution.get("ordering"), path + ".ordering"))
                || integer(execution.get("measured_full_passes"), path + ".measured_full_passes") != 1)
            throw new IllegalArgumentException(path + " does not match the v1 sequential execution profile");
        long warmups = integer(execution.get("warmup_full_passes"), path + ".warmup_full_passes");
        long repetitions = integer(execution.get("independent_repetitions"), path + ".independent_repetitions");
        if (warmups < 0 || warmups > 1 || repetitions < 1 || repetitions > 3)
            throw new IllegalArgumentException(path + " has unsupported warmup/repetition settings");
    }

    private static int execute(LoadedSuite suite, Options options, Path repository, long buildElapsedNs) throws Exception {
        Files.createDirectories(options.output());
        String runId = "benchmark-" + RUN_ID_TIME.format(Instant.now()) + "-" + UUID.randomUUID().toString().substring(0, 8);
        Path staging = options.output().resolve("." + runId + ".tmp");
        Path destination = options.output().resolve(runId);
        if (Files.exists(staging) || Files.exists(destination)) throw new IOException("report destination already exists");
        Files.createDirectory(staging);
        Files.createDirectory(staging.resolve("samples"));
        Files.createDirectory(staging.resolve(".workers"));
        try {
        Map<String, Object> report = reportBase(suite, runId, buildElapsedNs, repository);
        List<Object> reportWorkloads = array(report.get("workloads"), "report.workloads");
        List<Object> topDiagnostics = array(report.get("diagnostics"), "report.diagnostics");
        int finalStatus = 0;
        Map<String, Object> firstClock = null;
        System.out.println("suite " + suite.suite().get("suite_id") + " version " + suite.suite().get("suite_version")
                + " sha256 " + suite.sha256());
        for (LoadedWorkload workload : suite.workloads()) {
            String workloadId = text(workload.definition().get("workload_id"), "workload_id");
            Map<String, Object> result = workloadResultTemplate(repository);
            populateWorkload(result, workload, workloadId);
            ChildResult conformance = runConformance(workload, staging, repository, workloadId);
            long conformanceDuration = conformance.elapsedNs();
            Map<String, Object> conformanceSummary = conformance.conformance();
            if (conformance.result() == null) {
                populateFailedConformance(result, workload.caseCount(), conformance.error());
                result.put("state", "failed");
                topDiagnostics.add(diagnostic("error", "CONFORMANCE_PROCESS_FAILED", workloadId + ": " + conformance.error(), workloadId, null));
                reportWorkloads.add(result);
                report.put("state", "failed");
                finalStatus = 4;
                System.err.println("conformance process failed: " + workloadId + ": " + conformance.error());
                break;
            }
            put(result, "conformance", conformanceSummary);
            if (!"passed".equals(conformanceSummary.get("status"))) {
                result.put("state", "failed");
                reportWorkloads.add(result);
                report.put("state", "failed");
                topDiagnostics.add(diagnostic("error", "SEMANTIC_CONFORMANCE_FAILED", workloadId
                        + " failed full semantic verification before measurement", workloadId, null));
                finalStatus = 5;
                System.err.println("conformance failed: " + workloadId + "; no repetitions started");
                break;
            }
            System.out.printf(Locale.ROOT, "[%s] conformance passed: %d cases%n", workloadId,
                    integer(conformanceSummary.get("cases_checked"), "cases_checked"));
            Map<String, Object> execution = object(workload.definition().get("execution"), workloadId + ".execution");
            int repetitions = Math.toIntExact(integer(execution.get("independent_repetitions"), "independent_repetitions"));
            int warmups = Math.toIntExact(integer(execution.get("warmup_full_passes"), "warmup_full_passes"));
            boolean workloadFailed = false;
            for (int repetitionIndex = 0; repetitionIndex < repetitions; repetitionIndex++) {
                String repetitionId = String.format(Locale.ROOT, "rep-%02d", repetitionIndex + 1);
                System.out.printf("[%s] starting %s/%d warmup=%d%n", workloadId, repetitionId, repetitions, warmups);
                ChildResult child = runMeasurement(workload, staging, repository, workloadId, repetitionId, warmups);
                if (child.result() == null) {
                    Map<String, Object> failed = failedRepetitionTemplate(repository, repetitionId, child.error());
                    setPhase(failed, "process_startup", child.startupNs());
                    setPhase(failed, "semantic_conformance", conformanceDuration);
                    attachResources(failed, child.resources(), topDiagnostics, workloadId, repetitionId);
                    array(result.get("repetitions"), "repetitions").add(failed);
                    result.put("state", "failed");
                    topDiagnostics.add(diagnostic("error", "WORKER_PROCESS_FAILED", workloadId + " " + repetitionId
                            + ": " + child.error(), workloadId, repetitionId));
                    workloadFailed = true;
                    finalStatus = 4;
                    System.err.println("worker failed: " + workloadId + " " + repetitionId + ": " + child.error());
                    break;
                }
                Map<String, Object> repetition = object(child.result().get("repetition"), "worker.repetition");
                setPhase(repetition, "process_startup", child.startupNs());
                setPhase(repetition, "semantic_conformance", conformanceDuration);
                attachResources(repetition, child.resources(), topDiagnostics, workloadId, repetitionId);
                Map<String, Object> clock = object(child.result().get("clock"), "worker.clock");
                if (firstClock == null) firstClock = clock;
                List<Object> samples = array(child.result().get("latency_samples"), "worker.latency_samples");
                writeSidecarAndSetReference(repetition, samples, staging, workloadId, repetitionId);
                verifyRepetition(repetition, workload.caseCount(), samples.size(), workloadId, repetitionId);
                array(result.get("repetitions"), "repetitions").add(repetition);
                if (!"complete".equals(repetition.get("state"))) {
                    result.put("state", "failed");
                    workloadFailed = true;
                    finalStatus = 4;
                    System.err.println("repetition failed: " + workloadId + " " + repetitionId);
                    break;
                }
                System.out.printf(Locale.ROOT, "[%s] %s complete: %.2f eval/s p50=%s ns p99=%s ns%n",
                        workloadId, repetitionId, decimal(repetition.get("throughput_evaluations_per_second")),
                        value(repetition, "latency", "p50_ns"), value(repetition, "latency", "p99_ns"));
            }
            if (!workloadFailed) result.put("state", "complete");
            reportWorkloads.add(result);
            if (workloadFailed) {
                report.put("state", "failed");
                break;
            }
        }
        if (finalStatus == 0 && reportWorkloads.size() == suite.workloads().size()) {
            report.put("state", "complete");
            validateCompleteReport(report, suite);
        } else if (finalStatus == 0) {
            report.put("state", "aborted");
            finalStatus = 4;
            topDiagnostics.add(diagnostic("error", "SUITE_ABORTED", "suite did not complete all workloads", null, null));
        }
        if (firstClock != null) populateClock(report, firstClock);
        removeStaging(staging.resolve(".workers"));
        publishReport(report, staging, destination);
        System.out.println("report: " + destination.resolve("report.json"));
        return finalStatus;
        } catch (Exception failure) {
            try { removeStaging(staging); }
            catch (IOException cleanupFailure) { failure.addSuppressed(cleanupFailure); }
            throw failure;
        }
    }

    private static void removeStaging(Path staging) throws IOException {
        if (!Files.exists(staging)) return;
        try (var paths = Files.walk(staging)) {
            for (Path path : paths.sorted(java.util.Comparator.reverseOrder()).toList()) Files.deleteIfExists(path);
        }
    }

    private static ChildResult runConformance(LoadedWorkload workload, Path staging, Path repository, String workloadId)
            throws IOException, InterruptedException {
        Path resultPath = staging.resolve(".workers").resolve(workloadId + "-conformance.json");
        List<String> args = new ArrayList<>(List.of("--worker", "--mode", "conform", "--result", resultPath.toString(),
                "--fixture", workload.fixture().toString()));
        for (Path fixture : workload.conformanceFixtures()) args.addAll(List.of("--conformance-fixture", fixture.toString()));
        ChildResult child = launchChild(args, resultPath, staging.resolve(".workers").resolve(workloadId + "-conformance.time"), repository);
        Map<String, Object> summary = child.result() == null ? null : child.result();
        if (summary != null) {
            Map<String, Object> conformance = PortableFixtureCodec.map("status",
                    bool(summary.get("successful"), "successful") ? "passed" : "failed",
                    "expected_origin_counts", object(summary.get("expected_origin_counts"), "expected_origin_counts"),
                    "cases_checked", integer(summary.get("cases_checked"), "cases_checked"),
                    "mismatch_count", integer(summary.get("mismatch_count"), "mismatch_count"),
                    "mismatch_examples", array(summary.get("mismatch_examples"), "mismatch_examples"));
            return new ChildResult(summary, conformance, child.exitCode(), child.startupNs(), child.elapsedNs(), child.resources(), child.error());
        }
        return new ChildResult(null, null, child.exitCode(), child.startupNs(), child.elapsedNs(), child.resources(), child.error());
    }

    private static ChildResult runMeasurement(LoadedWorkload workload, Path staging, Path repository,
            String workloadId, String repetitionId, int warmups) throws IOException, InterruptedException {
        Path resultPath = staging.resolve(".workers").resolve(workloadId + "-" + repetitionId + ".json");
        Path timePath = staging.resolve(".workers").resolve(workloadId + "-" + repetitionId + ".time");
        List<String> args = List.of("--worker", "--mode", "measure", "--fixture", workload.fixture().toString(),
                "--warmups", Integer.toString(warmups), "--repetition", repetitionId, "--result", resultPath.toString());
        return launchChild(args, resultPath, timePath, repository);
    }

    private static ChildResult launchChild(List<String> arguments, Path resultPath, Path timePath, Path repository)
            throws IOException, InterruptedException {
        List<String> command = new ArrayList<>();
        ResourceTool tool = ResourceTool.detect();
        if (tool.available()) command.addAll(tool.prefix());
        command.add(Path.of(System.getProperty("java.home"), "bin", "java").toString());
        command.add("-Dscreeninglab.repository=" + repository);
        command.add("-Dscreeninglab.javaProject=" + javaProject(repository));
        command.add("-jar");
        command.add(javaProject(repository).resolve("target/screening-lab-0.1.0-SNAPSHOT.jar").toString());
        command.add("--benchmark");
        command.addAll(arguments);
        ProcessBuilder builder = new ProcessBuilder(command).directory(repository.toFile());
        builder.redirectError(timePath.toFile());
        long processStart = System.nanoTime();
        Process process = builder.start();
        Long startupNs = null;
        String markerError = null;
        try (BufferedReader reader = process.inputReader(StandardCharsets.UTF_8)) {
            String line;
            boolean markerFound = false;
            while ((line = reader.readLine()) != null) {
                if (line.equals(BenchmarkWorker.READY_MARKER)) {
                    startupNs = System.nanoTime() - processStart;
                    markerFound = true;
                    break;
                }
                markerError = "unexpected worker stdout before readiness marker: " + line;
            }
            if (markerFound) while (reader.readLine() != null) { }
        } catch (IOException exception) {
            markerError = "could not read worker readiness marker: " + message(exception);
        }
        int exitCode = process.waitFor();
        long elapsed = System.nanoTime() - processStart;
        Map<String, Object> result = null;
        if (Files.isRegularFile(resultPath)) {
            try { result = object(FixtureJson.parse(Files.readString(resultPath, StandardCharsets.UTF_8)), "worker result"); }
            catch (Exception exception) { markerError = "worker result is invalid: " + message(exception); }
        }
        String timeLog = Files.exists(timePath) ? Files.readString(timePath, StandardCharsets.UTF_8) : "";
        ResourceValues resources = tool.parse(timeLog);
        String error = markerError;
        if (startupNs == null && error == null) error = "worker exited before readiness marker";
        if (exitCode != 0 && error == null && result == null) error = "worker exited with code " + exitCode + ": " + timeLog.strip();
        return new ChildResult(result, null, exitCode, startupNs, elapsed, resources, error);
    }

    private static void attachResources(Map<String, Object> repetition, ResourceValues resources,
            List<Object> diagnostics, String workload, String repetitionId) {
        Map<String, Object> values = object(repetition.get("resources"), "resources");
        values.put("process_user_cpu_ns", resources.userNs());
        values.put("process_system_cpu_ns", resources.systemNs());
        values.put("peak_rss_bytes", resources.peakRssBytes());
        values.put("method", resources.method());
        if (resources.userNs() == null || resources.systemNs() == null || resources.peakRssBytes() == null)
            diagnostics.add(diagnostic("warning", "RESOURCE_METRIC_UNAVAILABLE",
                    "one or more whole-process metrics could not be collected: " + resources.reason(), workload, repetitionId));
    }

    private static void setPhase(Map<String, Object> repetition, String phase, Long value) {
        object(repetition.get("phase_durations_ns"), "phase_durations_ns").put(phase, value);
    }

    private static Map<String, Object> reportBase(LoadedSuite suite, String runId, long buildElapsedNs, Path repository) throws Exception {
        Map<String, Object> template = object(FixtureJson.parse(Files.readString(
                repository.resolve("benchmarks/examples/example-complete-report.json"), StandardCharsets.UTF_8)), "example report");
        template.put("schema_version", REPORT_SCHEMA);
        template.put("protocol_version", PROTOCOL);
        template.put("report_kind", "measured");
        template.put("run_id", runId);
        template.put("generated_at_utc", Instant.now().toString());
        template.put("state", "aborted");
        Map<String, Object> implementation = object(template.get("implementation"), "implementation");
        implementation.put("engine_id", "reference-screening-engine");
        implementation.put("engine_version", "1");
        implementation.put("algorithm_class", "exhaustive");
        implementation.put("algorithm", PortableFixtureCodec.map("id", "exhaustive-reference", "version", "1",
                "strategy_id", "EXACT_NAME", "strategy_version", "1"));
        implementation.put("commit", git(repository, "rev-parse", "HEAD").strip());
        implementation.put("dirty", !git(repository, "status", "--porcelain").isBlank());
        implementation.put("toolchain_versions", PortableFixtureCodec.map("java_runtime", System.getProperty("java.runtime.version"),
                "java_vm", System.getProperty("java.vm.name") + " " + System.getProperty("java.vm.version"),
                "maven", mavenVersion(javaProject(repository))));
        implementation.put("target_architecture", System.getProperty("os.arch"));
        implementation.put("optimization_flags", List.of());
        implementation.put("build_elapsed_ns", buildElapsedNs);
        implementation.put("build_measurement_method", "System.nanoTime around one Maven Wrapper -q -DskipTests package invocation; build occurs once per benchmark command");

        Map<String, Object> environment = object(template.get("environment"), "environment");
        environment.put("os_name", System.getProperty("os.name"));
        environment.put("os_version", System.getProperty("os.version"));
        environment.put("architecture", System.getProperty("os.arch"));
        environment.put("cpu_model", cpuModel());
        environment.put("logical_cores", Runtime.getRuntime().availableProcessors());
        environment.put("physical_cores", physicalCores());
        environment.put("ram_bytes", memoryBytes());
        environment.put("power_mode", null);
        environment.put("affinity_or_limits", null);
        environment.put("resource_measurement", PortableFixtureCodec.map("method", ResourceTool.detect().method(),
                "scope", "whole_process"));
        environment.put("timer", PortableFixtureCodec.map("name", "java.lang.System.nanoTime",
                "resolution_ns", null, "empty_loop_overhead_ns", null,
                "calibration_method", "not calibrated because no worker has completed"));
        Map<String, Object> suiteAttribution = object(template.get("suite"), "suite");
        suiteAttribution.put("suite_id", suite.suite().get("suite_id"));
        suiteAttribution.put("suite_version", suite.suite().get("suite_version"));
        suiteAttribution.put("suite_sha256", suite.sha256());
        suiteAttribution.put("protocol_profile", "closed-loop-sequential-v1");
        suiteAttribution.put("protocol_version", suite.suite().get("protocol_version"));
        suiteAttribution.put("schema_version", suite.suite().get("schema_version"));
        suiteAttribution.put("fixture_schema_version", suite.suite().get("fixture_schema_version"));
        template.put("workloads", new ArrayList<>());
        template.put("runtime_metrics", new LinkedHashMap<>());
        template.put("diagnostics", new ArrayList<>());
        List<Object> diagnostics = array(template.get("diagnostics"), "diagnostics");
        if (environment.get("cpu_model") == null) diagnostics.add(diagnostic("warning", "CPU_MODEL_UNAVAILABLE", "CPU model could not be read on this host", null, null));
        if (environment.get("physical_cores") == null) diagnostics.add(diagnostic("warning", "PHYSICAL_CORES_UNAVAILABLE", "physical core count could not be determined", null, null));
        if (environment.get("ram_bytes") == null) diagnostics.add(diagnostic("warning", "RAM_SIZE_UNAVAILABLE", "physical memory size could not be determined", null, null));
        diagnostics.add(diagnostic("warning", "POWER_AND_AFFINITY_UNAVAILABLE", "power mode and process affinity/resource limits were not reported by this host adapter", null, null));
        return template;
    }

    private static void populateWorkload(Map<String, Object> result, LoadedWorkload loaded, String id) {
        Map<String, Object> definition = object(loaded.definition().get("definition"), "definition");
        Map<String, Object> data = object(definition.get("dataset"), "dataset");
        Map<String, Object> request = object(definition.get("request"), "request");
        Map<String, Object> fixture = object(loaded.definition().get("fixture"), "fixture");
        result.put("workload_id", id);
        result.put("state", "aborted");
        result.put("fixture_hashes", PortableFixtureCodec.map("manifest.json", fixture.get("manifest_sha256"),
                "datasets.json", object(fixture.get("payload_sha256"), "payloads").get("datasets.json"),
                "policies.json", object(fixture.get("payload_sha256"), "payloads").get("policies.json"),
                "cases.jsonl", object(fixture.get("payload_sha256"), "payloads").get("cases.jsonl")));
        result.put("snapshot_semantic_fingerprint", object(fixture.get("snapshot"), "snapshot").get("semantic_fingerprint"));
        result.put("policy", object(request.get("policy"), "policy"));
        result.put("source_record_count", data.get("source_record_count"));
        result.put("name_occurrence_count", Math.multiplyExact(integer(data.get("source_record_count"), "source_record_count"), integer(data.get("name_occurrences_per_record"), "name_occurrences_per_record")));
        result.put("request_count", request.get("request_count"));
        result.put("subjects_per_request", request.get("subjects_per_request"));
        result.put("case_range", loaded.definition().get("case_range"));
        result.put("worker_count", 1);
        result.put("ordering", "ascending-ordinal");
        Map<String, Object> execution = object(loaded.definition().get("execution"), "execution");
        result.put("warmup_full_passes", execution.get("warmup_full_passes"));
        result.put("measured_full_passes", 1);
        result.put("configured_repetitions", execution.get("independent_repetitions"));
        result.put("conformance", PortableFixtureCodec.map("status", "not_run",
                "expected_origin_counts", PortableFixtureCodec.map("handcrafted", 0, "reference-generated", 0),
                "cases_checked", 0, "mismatch_count", 0, "mismatch_examples", List.of()));
        result.put("synthetic_identity_metrics", unavailableTruth("synthetic identity truth was kept outside evaluation and was not collected by this runner"));
        result.put("repetitions", new ArrayList<>());
    }

    private static Map<String, Object> workloadResultTemplate(Path repository) throws IOException {
        Map<String, Object> example = object(FixtureJson.parse(Files.readString(
                repository.resolve("benchmarks/examples/example-complete-report.json"), StandardCharsets.UTF_8)), "example");
        return deepCopy(object(array(example.get("workloads"), "workloads").getFirst(), "workload"));
    }

    private static Map<String, Object> failedRepetitionTemplate(Path repository, String id, String error) throws IOException {
        Map<String, Object> example = object(FixtureJson.parse(Files.readString(
                repository.resolve("benchmarks/examples/example-complete-report.json"), StandardCharsets.UTF_8)), "example");
        Map<String, Object> rep = object(array(object(array(example.get("workloads"), "workloads").getFirst(), "workload")
                .get("repetitions"), "repetitions").getFirst(), "repetition");
        rep = deepCopy(rep);
        rep.put("repetition_id", id);
        rep.put("state", "failed");
        rep.put("diagnostics", List.of(diagnostic("error", "WORKER_PROCESS_FAILED", error, null, id)));
        Map<String, Object> digest = object(rep.get("digest_validation"), "digest");
        digest.put("measured_sha256", null); digest.put("untimed_sha256", null); digest.put("matches_untimed", null);
        rep.put("attempted_evaluations", 0); rep.put("returned_evaluations", 0);
        rep.put("status_counts", zeroStatusCounts()); rep.put("decision_counts", zeroDecisionCounts());
        rep.put("subjects_submitted", 0); rep.put("subjects_selected", 0); rep.put("loop_elapsed_ns", null);
        rep.put("throughput_evaluations_per_second", null);
        Map<String, Object> latency = object(rep.get("latency"), "latency");
        latency.put("sample_count", 0); latency.put("minimum_ns", null); latency.put("maximum_ns", null);
        latency.put("mean_ns", null); latency.put("p50_ns", null); latency.put("p95_ns", null);
        latency.put("p99_ns", null); latency.put("p99_9_ns", null); latency.put("low_sample_percentiles", List.of());
        latency.put("samples", PortableFixtureCodec.map("kind", "inline", "unit", "ns", "values", List.of()));
        Map<String, Object> phases = object(rep.get("phase_durations_ns"), "phase_durations_ns");
        for (String phase : List.of("process_startup", "fixture_integrity_parse", "snapshot_compile", "request_materialization",
                "semantic_conformance", "warmup", "measured_loop", "untimed_digest_validation", "report_writing"))
            phases.put(phase, null);
        return rep;
    }

    private static void populateFailedConformance(Map<String, Object> result, long caseCount, String error) {
        result.put("conformance", PortableFixtureCodec.map("status", "failed",
                "expected_origin_counts", PortableFixtureCodec.map("handcrafted", 0, "reference-generated", 0),
                "cases_checked", 0, "mismatch_count", 0,
                "mismatch_examples", List.of(PortableFixtureCodec.map("ordinal", 0, "field_path", "process",
                        "expected", "completed conformance", "actual", error))));
    }

    private static void writeSidecarAndSetReference(Map<String, Object> repetition, List<Object> samples,
            Path staging, String workloadId, String repetitionId) throws IOException {
        String relative = "samples/" + workloadId.toLowerCase(Locale.ROOT) + "-" + repetitionId + "-latency-ns.jsonl";
        StringBuilder text = new StringBuilder();
        for (Object sample : samples) text.append(sample).append('\n');
        byte[] bytes = text.toString().getBytes(StandardCharsets.UTF_8);
        long start = System.nanoTime();
        Files.write(staging.resolve(relative), bytes);
        long writingNs = System.nanoTime() - start;
        Map<String, Object> latency = object(repetition.get("latency"), "latency");
        latency.put("samples", PortableFixtureCodec.map("kind", "sidecar", "path", relative,
                "count", samples.size(), "sha256", PortableFixtureCodec.sha256(staging.resolve(relative)),
                "encoding", "utf-8-lf-decimal-nanoseconds-v1", "unit", "ns"));
        setPhase(repetition, "report_writing", writingNs);
    }

    private static void verifyRepetition(Map<String, Object> repetition, long expectedCases, int sampleCount,
            String workloadId, String repetitionId) {
        if (integer(repetition.get("attempted_evaluations"), "attempted") != expectedCases
                || integer(repetition.get("returned_evaluations"), "returned") != expectedCases)
            throw new IllegalStateException(workloadId + " " + repetitionId + " did not attempt and return its complete range");
        Map<String, Object> statusCounts = object(repetition.get("status_counts"), "status_counts");
        Map<String, Object> decisionCounts = object(repetition.get("decision_counts"), "decision_counts");
        long statuses = statusCounts.values().stream().mapToLong(v -> integer(v, "status count")).sum();
        long decisions = decisionCounts.values().stream().mapToLong(v -> integer(v, "decision count")).sum();
        Map<String, Object> latency = object(repetition.get("latency"), "latency");
        if (statuses != expectedCases || decisions != expectedCases || sampleCount != expectedCases
                || integer(latency.get("sample_count"), "sample_count") != sampleCount)
            throw new IllegalStateException(workloadId + " " + repetitionId + " counts do not reconcile");
        Map<String, Object> digest = object(repetition.get("digest_validation"), "digest_validation");
        if (!bool(digest.get("matches_untimed"), "digest.matches_untimed"))
            throw new IllegalStateException(workloadId + " " + repetitionId + " digest validation failed");
    }

    private static void validateCompleteReport(Map<String, Object> report, LoadedSuite suite) {
        List<Object> workloads = array(report.get("workloads"), "workloads");
        if (workloads.size() != suite.workloads().size()) throw new IllegalStateException("complete report omitted suite workloads");
        for (int i = 0; i < workloads.size(); i++) {
            Map<String, Object> workload = object(workloads.get(i), "workload");
            LoadedWorkload expected = suite.workloads().get(i);
            String id = text(expected.definition().get("workload_id"), "workload_id");
            if (!id.equals(workload.get("workload_id")) || !"complete".equals(workload.get("state")))
                throw new IllegalStateException("workload order/state disagrees with published suite at " + id);
            Map<String, Object> conformance = object(workload.get("conformance"), "conformance");
            if (!"passed".equals(conformance.get("status")) || integer(conformance.get("mismatch_count"), "mismatch_count") != 0)
                throw new IllegalStateException("workload is not semantically conformant: " + id);
            List<Object> repetitions = array(workload.get("repetitions"), "repetitions");
            int wanted = Math.toIntExact(integer(object(expected.definition().get("execution"), "execution").get("independent_repetitions"), "repetitions"));
            if (repetitions.size() != wanted) throw new IllegalStateException("workload repetition count disagrees with suite: " + id);
            for (Object raw : repetitions) if (!"complete".equals(object(raw, "repetition").get("state")))
                throw new IllegalStateException("complete report contains a failed repetition: " + id);
        }
    }

    private static void publishReport(Map<String, Object> report, Path staging, Path destination) throws IOException {
        Files.writeString(staging.resolve("report.json"), FixtureJson.write(report) + "\n", StandardCharsets.UTF_8);
        try { Files.move(staging, destination, StandardCopyOption.ATOMIC_MOVE); }
        catch (java.nio.file.AtomicMoveNotSupportedException exception) {
            throw new IOException("report output does not support atomic directory rename", exception);
        }
    }

    private static void populateClock(Map<String, Object> report, Map<String, Object> clock) {
        Map<String, Object> environment = object(report.get("environment"), "environment");
        environment.put("timer", clock);
    }

    private static Map<String, Object> unavailableTruth(String reason) {
        return PortableFixtureCodec.map("state", "not_collected", "eligible_pairs", null,
                "expected_positive_pairs", null, "observed_positive_pairs", null, "true_positives", null,
                "false_positives", null, "false_negatives", null, "true_negatives", null,
                "excluded_incomplete", null, "excluded_rejected", null, "excluded_failed", null, "reason", reason);
    }

    private static Map<String, Object> zeroStatusCounts() {
        return PortableFixtureCodec.map("COMPLETED", 0, "INCOMPLETE", 0, "FAILED", 0, "REJECTED", 0);
    }
    private static Map<String, Object> zeroDecisionCounts() {
        return PortableFixtureCodec.map("NO_FINDING", 0, "POTENTIAL_MATCH", 0, "MATCH", 0, "UNDETERMINED", 0);
    }

    private static Map<String, Object> diagnostic(String severity, String code, String message, String workload, String repetition) {
        Map<String, Object> value = PortableFixtureCodec.map("severity", severity, "code", code, "message", message);
        if (workload != null) value.put("workload_id", workload);
        if (repetition != null) value.put("repetition_id", repetition);
        return value;
    }

    private static Path resolveLocator(Map<String, Object> locator, Path fixtureRoot, Path repository) throws IOException {
        String root = text(locator.get("root"), "locator.root");
        String relative = text(locator.get("path"), "locator.path");
        Path base = switch (root) {
            case "fixture_root" -> fixtureRoot;
            case "repository" -> repository;
            default -> throw new IllegalArgumentException("unsupported fixture locator root " + root);
        };
        Path rel = Path.of(relative);
        if (rel.isAbsolute() || relative.contains("\\") || rel.getNameCount() == 0)
            throw new IllegalArgumentException("unsafe fixture path " + relative);
        for (Path segment : rel) if (segment.toString().equals(".") || segment.toString().equals("..") || segment.toString().isBlank())
            throw new IllegalArgumentException("unsafe fixture path segment in " + relative);
        Path target = base.resolve(rel).normalize();
        if (!target.startsWith(base)) throw new IllegalArgumentException("fixture path escapes its declared root");
        requireNoSymlinkComponents(base.getRoot(), target);
        if (!Files.isDirectory(target)) throw new IllegalArgumentException("fixture directory does not exist: " + target);
        return target;
    }

    private static void requireRegularNoSymlinks(Path file, String description) throws IOException {
        Path absolute = file.toAbsolutePath().normalize();
        requireNoSymlinkComponents(absolute.getRoot(), absolute);
        if (!Files.isRegularFile(absolute)) throw new IllegalArgumentException(description + " does not exist: " + absolute);
    }

    private static void requireNoSymlinkComponents(Path root, Path target) throws IOException {
        Path current = root;
        for (Path segment : root.relativize(target)) {
            current = current.resolve(segment);
            if (Files.isSymbolicLink(current)) throw new IllegalArgumentException("symlink paths are not permitted: " + current);
        }
    }

    private static Map<String, Object> deepCopy(Map<String, Object> value) throws IOException {
        return object(FixtureJson.parse(FixtureJson.write(value)), "copy");
    }

    private static void put(Map<String, Object> object, String key, Object value) { object.put(key, value); }
    private static Object value(Map<String, Object> object, String nested, String key) { return object(object.get(nested), nested).get(key); }
    private static String mavenVersion(Path repository) throws IOException, InterruptedException {
        Process process = new ProcessBuilder(repository.resolve("mvnw").toString(), "--version").directory(repository.toFile()).redirectErrorStream(true).start();
        String output = new String(process.getInputStream().readAllBytes(), StandardCharsets.UTF_8);
        if (process.waitFor() != 0) return "unavailable";
        return output.lines().filter(line -> line.startsWith("Apache Maven ")).findFirst().orElse("unknown");
    }

    private static String git(Path repository, String... args) throws IOException, InterruptedException {
        List<String> command = new ArrayList<>(List.of("git")); command.addAll(Arrays.asList(args));
        Process process = new ProcessBuilder(command).directory(repository.toFile()).redirectErrorStream(true).start();
        String output = new String(process.getInputStream().readAllBytes(), StandardCharsets.UTF_8);
        if (process.waitFor() != 0) throw new IllegalStateException("git command failed: " + output);
        return output;
    }

    private static String cpuModel() {
        String os = System.getProperty("os.name").toLowerCase(Locale.ROOT);
        try {
            if (os.contains("mac")) return command("/usr/sbin/sysctl", "-n", "machdep.cpu.brand_string").strip();
            if (Files.exists(Path.of("/proc/cpuinfo"))) try (var lines = Files.lines(Path.of("/proc/cpuinfo"))) {
                return lines.filter(line -> line.startsWith("model name")).map(line -> line.substring(line.indexOf(':') + 1).strip()).findFirst().orElse(null);
            }
        } catch (Exception ignored) { }
        return null;
    }

    private static Long physicalCores() {
        String os = System.getProperty("os.name").toLowerCase(Locale.ROOT);
        try {
            if (os.contains("mac")) return Long.parseLong(command("/usr/sbin/sysctl", "-n", "hw.physicalcpu").strip());
            if (Files.exists(Path.of("/proc/cpuinfo"))) {
                try (var lines = Files.lines(Path.of("/proc/cpuinfo"))) {
                    long cores = lines.filter(line -> line.startsWith("core id")).map(line -> line.substring(line.indexOf(':') + 1).strip()).distinct().count();
                    return cores == 0 ? null : cores;
                }
            }
        } catch (Exception ignored) { }
        return null;
    }

    private static Long memoryBytes() {
        String os = System.getProperty("os.name").toLowerCase(Locale.ROOT);
        try {
            if (os.contains("mac")) return Long.parseLong(command("/usr/sbin/sysctl", "-n", "hw.memsize").strip());
            if (Files.exists(Path.of("/proc/meminfo"))) try (var lines = Files.lines(Path.of("/proc/meminfo"))) {
                String line = lines.filter(value -> value.startsWith("MemTotal:")).findFirst().orElse(null);
                if (line != null) return Math.multiplyExact(Long.parseLong(line.replaceAll("[^0-9]", "").strip()), 1024L);
            }
        } catch (Exception ignored) { }
        return null;
    }

    private static String command(String... command) throws IOException, InterruptedException {
        Process process = new ProcessBuilder(command).redirectErrorStream(true).start();
        String result = new String(process.getInputStream().readAllBytes(), StandardCharsets.UTF_8);
        if (process.waitFor() != 0) throw new IOException("command returned " + process.exitValue());
        return result;
    }

    private static double decimal(Object value) { return value instanceof BigDecimal d ? d.doubleValue() : ((Number) value).doubleValue(); }
    private static String message(Exception exception) { return exception.getMessage() == null ? exception.getClass().getSimpleName() : exception.getMessage(); }
    @SuppressWarnings("unchecked") private static Map<String, Object> object(Object value, String path) {
        if (!(value instanceof Map<?, ?> map)) throw new IllegalArgumentException(path + " must be an object");
        return (Map<String, Object>) map;
    }
    @SuppressWarnings("unchecked") private static List<Object> array(Object value, String path) {
        if (!(value instanceof List<?> list)) throw new IllegalArgumentException(path + " must be an array");
        return (List<Object>) list;
    }
    private static String text(Object value, String path) { if (!(value instanceof String text)) throw new IllegalArgumentException(path + " must be text"); return text; }
    private static long integer(Object value, String path) { if (!(value instanceof Long number)) throw new IllegalArgumentException(path + " must be an integer"); return number; }
    private static boolean bool(Object value, String path) { if (!(value instanceof Boolean result)) throw new IllegalArgumentException(path + " must be boolean"); return result; }

    private record LoadedSuite(Path path, byte[] bytes, String sha256, Map<String, Object> suite, List<LoadedWorkload> workloads) { }
    private record LoadedWorkload(Map<String, Object> definition, Path fixture, PortableFixtureBundle bundle,
            List<Path> conformanceFixtures) {
        long caseCount() { return bundle.caseCount(); }
    }
    private record Options(Path suite, Path fixtures, Path output, boolean help) {
        static Options parse(String[] args, Path repository, Path caller) {
            Path suite = repository.resolve("benchmarks/suites/reference-v1.json");
            Path fixtures = repository.resolve("benchmarks/fixtures");
            Path output = repository.resolve("benchmarks/results");
            boolean help = false;
            for (int i = 0; i < args.length; i++) {
                switch (args[i]) {
                    case "--help", "-h" -> help = true;
                    case "--suite" -> {
                        if (++i >= args.length) throw new IllegalArgumentException("--suite requires an ID or path");
                        String value = args[i];
                        Path path = Path.of(value);
                        if (!path.isAbsolute() && !value.contains("/") && !value.contains("\\") && !value.endsWith(".json"))
                            suite = repository.resolve("benchmarks/suites").resolve(value + ".json");
                        else suite = path.isAbsolute() ? path : caller.resolve(path);
                    }
                    case "--fixtures" -> { if (++i >= args.length) throw new IllegalArgumentException("--fixtures requires a directory"); fixtures = resolve(caller, args[i]); }
                    case "--output" -> { if (++i >= args.length) throw new IllegalArgumentException("--output requires a directory"); output = resolve(caller, args[i]); }
                    default -> throw new IllegalArgumentException("unknown benchmark option " + args[i]);
                }
            }
            return new Options(suite.toAbsolutePath().normalize(), fixtures.toAbsolutePath().normalize(), output.toAbsolutePath().normalize(), help);
        }
        private static Path resolve(Path caller, String value) { Path path = Path.of(value); return path.isAbsolute() ? path.normalize() : caller.resolve(path).normalize(); }
    }

    private record ChildResult(Map<String, Object> result, Map<String, Object> conformance, int exitCode,
            Long startupNs, long elapsedNs, ResourceValues resources, String error) { }
    private record ResourceValues(Long userNs, Long systemNs, Long peakRssBytes, String method, String reason) { }

    private record ResourceTool(boolean available, List<String> prefix, String method, boolean mac) {
        static ResourceTool detect() {
            Path time = Path.of("/usr/bin/time");
            if (!Files.isExecutable(time)) return new ResourceTool(false, List.of(), "unavailable; /usr/bin/time not found", false);
            boolean mac = System.getProperty("os.name").toLowerCase(Locale.ROOT).contains("mac");
            return mac ? new ResourceTool(true, List.of(time.toString(), "-lp"), "/usr/bin/time -lp; whole child process; peak RSS in bytes when host permissions allow", true)
                    : new ResourceTool(true, List.of(time.toString(), "-v"), "/usr/bin/time -v; whole child process; peak RSS reported in KiB and converted to bytes", false);
        }
        ResourceValues parse(String output) {
            if (!available) return new ResourceValues(null, null, null, method, "external timing utility unavailable");
            String user = mac ? first(output, "(?m)^user\\s+([0-9.]+)") : first(output, "User time \\(seconds\\):\\s*([0-9.]+)");
            String system = mac ? first(output, "(?m)^sys\\s+([0-9.]+)") : first(output, "System time \\(seconds\\):\\s*([0-9.]+)");
            String rss = mac ? first(output, "maximum resident set size\\s+([0-9]+)") : first(output, "Maximum resident set size \\(kbytes\\):\\s*([0-9]+)");
            Long userNs = secondsToNanos(user);
            Long systemNs = secondsToNanos(system);
            Long rssBytes = null;
            if (rss != null) try { rssBytes = Math.multiplyExact(Long.parseLong(rss), mac ? 1L : 1024L); } catch (RuntimeException ignored) { }
            String reason = userNs == null || systemNs == null || rssBytes == null ? "time output did not contain every expected metric" : "";
            return new ResourceValues(userNs, systemNs, rssBytes, method, reason);
        }
        private static String first(String output, String regex) {
            Matcher matcher = Pattern.compile(regex).matcher(output);
            return matcher.find() ? matcher.group(1) : null;
        }
        private static Long secondsToNanos(String seconds) {
            if (seconds == null) return null;
            try { return new BigDecimal(seconds).multiply(BigDecimal.valueOf(1_000_000_000L)).setScale(0, java.math.RoundingMode.HALF_UP).longValueExact(); }
            catch (RuntimeException exception) { return null; }
        }
    }
}
