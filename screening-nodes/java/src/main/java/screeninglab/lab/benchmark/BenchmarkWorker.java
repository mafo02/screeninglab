package screeninglab.lab.benchmark;

import java.io.BufferedReader;
import java.io.IOException;
import java.math.BigDecimal;
import java.math.MathContext;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.EnumMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import screeninglab.control.compilation.SnapshotCompiler;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.outcome.ExecutionStatus;
import screeninglab.domain.outcome.ScreeningDecision;
import screeninglab.lab.fixtures.FixtureJson;
import screeninglab.lab.fixtures.PortableFixtureBundle;
import screeninglab.lab.fixtures.PortableFixtureCase;
import screeninglab.lab.fixtures.PortableFixtureCodec;
import screeninglab.lab.fixtures.PortableFixtureVerifier;
import screeninglab.prepared.CompiledSnapshot;
import screeninglab.screening.reference.ReferenceScreeningEngine;

/** Fresh-JVM work for conformance and timed repetitions. */
final class BenchmarkWorker {
    static final String READY_MARKER = "SCREENINGLAB_BENCH_READY_V1";
    private static volatile long warmupSink;

    private BenchmarkWorker() { }

    static int run(List<String> arguments) throws Exception {
        WorkerArguments args = WorkerArguments.parse(arguments);
        System.out.println(READY_MARKER);
        System.out.flush();
        if (args.mode().equals("conform")) return conform(args);
        return measure(args);
    }

    private static int conform(WorkerArguments args) throws IOException {
        long cases = 0;
        long mismatches = 0;
        long handcrafted = 0;
        long referenceGenerated = 0;
        List<Object> examples = new ArrayList<>();
        List<Object> diagnostics = new ArrayList<>();
        boolean successful = true;
        for (Path fixture : args.fixtures()) {
            try {
                var summary = new PortableFixtureVerifier().verify(fixture);
                cases = Math.addExact(cases, summary.casesVerified());
                mismatches = Math.addExact(mismatches, summary.mismatchCount());
                handcrafted = Math.addExact(handcrafted, summary.handcraftedCases());
                referenceGenerated = Math.addExact(referenceGenerated, summary.referenceGeneratedCases());
                successful &= summary.successful();
                for (var mismatch : summary.mismatchExamples()) {
                    if (examples.size() >= 20) break;
                    examples.add(PortableFixtureCodec.map("ordinal", mismatch.ordinal(), "field_path", mismatch.fieldPath(),
                            "expected", mismatch.expectedValue(), "actual", mismatch.actualValue()));
                }
            } catch (Exception exception) {
                successful = false;
                diagnostics.add(diagnostic("error", "CONFORMANCE_INPUT_ERROR", fixture + ": " + message(exception)));
            }
        }
        Map<String, Object> result = PortableFixtureCodec.map("successful", successful,
                "cases_checked", cases, "mismatch_count", mismatches,
                "expected_origin_counts", PortableFixtureCodec.map("handcrafted", handcrafted,
                        "reference-generated", referenceGenerated),
                "mismatch_examples", examples, "diagnostics", diagnostics);
        writeResult(args.result(), result);
        return successful && mismatches == 0 ? 0 : 5;
    }

    private static int measure(WorkerArguments args) throws Exception {
        List<Object> diagnostics = new ArrayList<>();
        long parseStart = System.nanoTime();
        PortableFixtureBundle bundle = PortableFixtureCodec.readBundle(args.fixture());
        long fixtureParse = System.nanoTime() - parseStart;

        long compileStart = System.nanoTime();
        CompiledSnapshot snapshot = new SnapshotCompiler().compile(bundle.snapshot(), bundle.datasets(), bundle.policies(), Runtime.version().toString());
        long compile = System.nanoTime() - compileStart;
        if (!snapshot.manifest().semanticFingerprint().equals(bundle.semanticFingerprint()))
            throw new IllegalArgumentException("fixture snapshot semantic fingerprint does not match recompilation");
        ReferenceScreeningEngine engine = new ReferenceScreeningEngine(snapshot);

        long materializeStart = System.nanoTime();
        List<screeninglab.domain.input.ScreeningRequest> requests = new ArrayList<>(Math.toIntExact(bundle.caseCount()));
        try (BufferedReader reader = Files.newBufferedReader(bundle.casesFile(), StandardCharsets.UTF_8)) {
            long ordinal = bundle.startOrdinal();
            String line;
            while ((line = reader.readLine()) != null) {
                PortableFixtureCase fixtureCase = PortableFixtureCodec.readCase(line, ordinal++);
                requests.add(fixtureCase.request());
            }
        }
        if (requests.size() != bundle.caseCount()) throw new IllegalArgumentException("request materialization count disagrees with manifest");
        long materialize = System.nanoTime() - materializeStart;
        var clock = calibrateClock();

        long warmupStart = System.nanoTime();
        for (int pass = 0; pass < args.warmups(); pass++) {
            SemanticOutcomeChecksum warmup = new SemanticOutcomeChecksum(requests.size(), snapshot);
            long ordinal = bundle.startOrdinal();
            for (var request : requests) warmup.accept(ordinal++, request, engine.evaluate(request));
            String digest = warmup.finishHex();
            warmupSink ^= Long.parseUnsignedLong(digest.substring(0, 16), 16);
        }
        long warmup = System.nanoTime() - warmupStart;

        long[] samples = new long[requests.size()];
        long attempted = 0;
        long returned = 0;
        long subjectsSubmitted = 0;
        long subjectsSelected = 0;
        EnumMap<ExecutionStatus, Long> statuses = new EnumMap<>(ExecutionStatus.class);
        EnumMap<ScreeningDecision, Long> decisions = new EnumMap<>(ScreeningDecision.class);
        for (ExecutionStatus status : ExecutionStatus.values()) statuses.put(status, 0L);
        for (ScreeningDecision decision : ScreeningDecision.values()) decisions.put(decision, 0L);
        var policy = snapshot.policies().get(requests.getFirst().policy());
        if (policy == null) throw new IllegalArgumentException("fixture request policy is absent from compiled snapshot");
        for (var request : requests) {
            subjectsSubmitted = Math.addExact(subjectsSubmitted, request.subjects().size());
            subjectsSelected = Math.addExact(subjectsSelected, request.subjects().stream()
                    .filter(subject -> policy.applicableRoles().contains(subject.role())).count());
        }

        String measuredDigest = null;
        String untimedDigest = null;
        boolean digestMatches = false;
        String executionFailure = null;
        SemanticOutcomeChecksum measured = new SemanticOutcomeChecksum(requests.size(), snapshot);
        long loopStart = System.nanoTime();
        try {
            long ordinal = bundle.startOrdinal();
            for (var request : requests) {
                attempted = Math.addExact(attempted, 1);
                long evaluationStart = System.nanoTime();
                var outcome = engine.evaluate(request);
                long evaluationEnd = System.nanoTime();
                long elapsed = Math.subtractExact(evaluationEnd, evaluationStart);
                statuses.merge(outcome.status(), 1L, Math::addExact);
                decisions.merge(outcome.decision(), 1L, Math::addExact);
                measured.accept(ordinal++, request, outcome);
                samples[Math.toIntExact(returned)] = elapsed;
                returned = Math.addExact(returned, 1);
            }
            measuredDigest = measured.finishHex();
        } catch (RuntimeException exception) {
            executionFailure = message(exception);
            diagnostics.add(diagnostic("error", "MEASURED_EXECUTION_FAILED", executionFailure));
        }
        long loopElapsed = System.nanoTime() - loopStart;

        long validationStart = System.nanoTime();
        if (executionFailure == null) {
            try {
                SemanticOutcomeChecksum validation = new SemanticOutcomeChecksum(requests.size(), snapshot);
                long ordinal = bundle.startOrdinal();
                for (var request : requests) validation.accept(ordinal++, request, engine.evaluate(request));
                untimedDigest = validation.finishHex();
                digestMatches = measuredDigest.equals(untimedDigest);
                if (!digestMatches) diagnostics.add(diagnostic("error", "DIGEST_MISMATCH",
                        "measured outcome checksum differs from the untimed validation pass"));
            } catch (RuntimeException exception) {
                diagnostics.add(diagnostic("error", "DIGEST_VALIDATION_FAILED", message(exception)));
            }
        }
        long validationElapsed = System.nanoTime() - validationStart;

        long[] actualSamples = Arrays.copyOf(samples, Math.toIntExact(returned));
        Map<String, Object> repetition = repetition(args, requests.size(), attempted, returned,
                subjectsSubmitted, subjectsSelected, statuses, decisions, loopElapsed, actualSamples,
                measuredDigest, untimedDigest, digestMatches, executionFailure, diagnostics,
                fixtureParse, compile, materialize, warmup, loopElapsed, validationElapsed,
                clock);
        List<Object> sampleValues = new ArrayList<>(actualSamples.length);
        for (long sample : actualSamples) sampleValues.add(sample);
        Map<String, Object> result = PortableFixtureCodec.map("repetition", repetition,
                "latency_samples", sampleValues, "clock", clock);
        writeResult(args.result(), result);
        return executionFailure == null && digestMatches && returned == requests.size() ? 0 : 4;
    }

    private static Map<String, Object> repetition(WorkerArguments args, long caseCount, long attempted, long returned,
            long subjectsSubmitted, long subjectsSelected, EnumMap<ExecutionStatus, Long> statuses,
            EnumMap<ScreeningDecision, Long> decisions, long loopElapsed, long[] samples,
            String measuredDigest, String untimedDigest, boolean digestMatches, String failure,
            List<Object> diagnostics, long fixtureParse, long compile, long materialize, long warmup,
            long measuredElapsed, long validationElapsed, Map<String, Object> clock) {
        Map<String, Object> phase = PortableFixtureCodec.map("process_startup", 0L,
                "fixture_integrity_parse", fixtureParse, "snapshot_compile", compile,
                "request_materialization", materialize, "semantic_conformance", 0L,
                "warmup", warmup, "measured_loop", loopElapsed,
                "untimed_digest_validation", validationElapsed, "report_writing", 0L);
        Map<String, Object> statusCounts = new LinkedHashMap<>();
        statuses.forEach((key, value) -> statusCounts.put(key.name(), value));
        Map<String, Object> decisionCounts = new LinkedHashMap<>();
        decisions.forEach((key, value) -> decisionCounts.put(key.name(), value));
        Map<String, Object> latency = latency(samples);
        BigDecimal throughput = returned == caseCount && loopElapsed > 0
                ? BigDecimal.valueOf(attempted).multiply(BigDecimal.valueOf(1_000_000_000L))
                        .divide(BigDecimal.valueOf(loopElapsed), MathContext.DECIMAL64)
                : null;
        List<Object> repetitionDiagnostics = new ArrayList<>(diagnostics);
        if (failure != null) repetitionDiagnostics.add(diagnostic("error", "REPETITION_FAILED", failure));
        return PortableFixtureCodec.map("repetition_id", args.repetitionId(),
                "state", failure == null && digestMatches && returned == caseCount ? "complete" : "failed",
                "phase_durations_ns", phase,
                "attempted_evaluations", attempted, "returned_evaluations", returned,
                "status_counts", statusCounts, "decision_counts", decisionCounts,
                "subjects_submitted", subjectsSubmitted, "subjects_selected", subjectsSelected,
                "loop_elapsed_ns", loopElapsed, "throughput_evaluations_per_second", throughput,
                "latency", latency,
                "digest_validation", PortableFixtureCodec.map("algorithm", SemanticOutcomeChecksum.ALGORITHM,
                        "measured_sha256", measuredDigest, "untimed_sha256", untimedDigest,
                        "matches_untimed", failure == null && measuredDigest != null && untimedDigest != null ? digestMatches : null),
                "resources", PortableFixtureCodec.map("process_user_cpu_ns", null, "process_system_cpu_ns", null,
                        "peak_rss_bytes", null, "scope", "whole_process", "method", "pending external process measurement"),
                "diagnostics", repetitionDiagnostics);
    }

    private static Map<String, Object> latency(long[] samples) {
        if (samples.length == 0) return PortableFixtureCodec.map("sample_count", 0L,
                "minimum_ns", null, "maximum_ns", null, "mean_ns", null,
                "p50_ns", null, "p95_ns", null, "p99_ns", null, "p99_9_ns", null,
                "low_sample_percentiles", List.of(),
                "samples", PortableFixtureCodec.map("kind", "sidecar", "path", "samples/unavailable.jsonl",
                        "count", 0, "sha256", "0".repeat(64), "encoding", "utf-8-lf-decimal-nanoseconds-v1", "unit", "ns"));
        long[] sorted = samples.clone();
        Arrays.sort(sorted);
        BigDecimal sum = BigDecimal.ZERO;
        for (long sample : samples) sum = sum.add(BigDecimal.valueOf(sample));
        List<String> low = new ArrayList<>();
        if (rank(0.50, sorted.length) < 20) low.add("p50");
        if (rank(0.95, sorted.length) < 20) low.add("p95");
        if (rank(0.99, sorted.length) < 20) low.add("p99");
        if (rank(0.999, sorted.length) < 20) low.add("p99.9");
        return PortableFixtureCodec.map("sample_count", samples.length,
                "minimum_ns", sorted[0], "maximum_ns", sorted[sorted.length - 1],
                "mean_ns", sum.divide(BigDecimal.valueOf(samples.length), MathContext.DECIMAL64),
                "p50_ns", percentile(sorted, 0.50), "p95_ns", percentile(sorted, 0.95),
                "p99_ns", percentile(sorted, 0.99), "p99_9_ns", percentile(sorted, 0.999),
                "low_sample_percentiles", low,
                "samples", PortableFixtureCodec.map("kind", "sidecar", "path", "pending",
                        "count", samples.length, "sha256", "0".repeat(64), "encoding", "utf-8-lf-decimal-nanoseconds-v1", "unit", "ns"));
    }

    private static long percentile(long[] sorted, double p) { return sorted[rank(p, sorted.length) - 1]; }
    private static int rank(double p, int sampleCount) { return (int) Math.ceil(p * sampleCount); }

    private static Map<String, Object> calibrateClock() {
        long minimumResolution = Long.MAX_VALUE;
        long minimumPair = Long.MAX_VALUE;
        for (int i = 0; i < 10_000; i++) {
            long first = System.nanoTime();
            long second = System.nanoTime();
            long third = System.nanoTime();
            minimumPair = Math.min(minimumPair, third - first);
            long resolution = second - first;
            if (resolution > 0) minimumResolution = Math.min(minimumResolution, resolution);
        }
        return PortableFixtureCodec.map("name", "java.lang.System.nanoTime", "resolution_ns",
                minimumResolution == Long.MAX_VALUE ? null : minimumResolution,
                "empty_loop_overhead_ns", minimumPair == Long.MAX_VALUE ? null : minimumPair,
                "calibration_method", "minimum positive consecutive System.nanoTime delta and minimum three-read empty-loop interval over 10000 samples");
    }

    private static void writeResult(Path path, Map<String, Object> result) throws IOException {
        Files.createDirectories(path.toAbsolutePath().normalize().getParent());
        Files.writeString(path, FixtureJson.write(result) + "\n", StandardCharsets.UTF_8);
    }

    private static Map<String, Object> diagnostic(String severity, String code, String message) {
        return PortableFixtureCodec.map("severity", severity, "code", code, "message", message);
    }

    private static String message(Exception exception) {
        return exception.getMessage() == null || exception.getMessage().isBlank()
                ? exception.getClass().getSimpleName() : exception.getMessage();
    }

    private record WorkerArguments(String mode, Path fixture, List<Path> fixtures, Path result,
            int warmups, String repetitionId) {
        static WorkerArguments parse(List<String> args) {
            String mode = null;
            Path fixture = null;
            Path result = null;
            int warmups = 0;
            String repetition = "rep-01";
            List<Path> fixtures = new ArrayList<>();
            for (int i = 0; i < args.size(); i++) {
                String key = args.get(i);
                if (i + 1 >= args.size()) throw new IllegalArgumentException(key + " requires a value");
                String value = args.get(++i);
                switch (key) {
                    case "--mode" -> mode = value;
                    case "--fixture" -> { fixture = Path.of(value); fixtures.add(fixture); }
                    case "--conformance-fixture" -> fixtures.add(Path.of(value));
                    case "--result" -> result = Path.of(value);
                    case "--warmups" -> warmups = Integer.parseInt(value);
                    case "--repetition" -> repetition = value;
                    default -> throw new IllegalArgumentException("unknown worker argument " + key);
                }
            }
            if (!("measure".equals(mode) || "conform".equals(mode))) throw new IllegalArgumentException("worker mode must be measure or conform");
            if (result == null) throw new IllegalArgumentException("worker result path is required");
            if (mode.equals("measure") && (fixture == null || warmups < 0 || warmups > 1))
                throw new IllegalArgumentException("measure mode requires one fixture and zero or one warmup");
            if (mode.equals("conform") && fixtures.isEmpty()) throw new IllegalArgumentException("conform mode requires fixtures");
            return new WorkerArguments(mode, fixture, List.copyOf(fixtures), result, warmups, repetition);
        }
    }
}
