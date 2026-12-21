package screeninglab.lab.fixtures;

import java.io.BufferedReader;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.ArrayList;
import java.util.List;
import screeninglab.control.compilation.SnapshotCompiler;
import screeninglab.domain.outcome.EvaluationAttribution;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.fingerprint.CanonicalSanctionsFingerprint;
import screeninglab.lab.execution.OutcomeComparison;
import screeninglab.lab.execution.ScreeningOutcomeComparator;
import screeninglab.prepared.CompiledSnapshot;
import screeninglab.screening.reference.ReferenceScreeningEngine;

/** Recompiles and verifies a portable bundle without consulting or mutating a laboratory session. */
public final class PortableFixtureVerifier {
    private final int maximumMismatchExamples;

    public PortableFixtureVerifier() { this(screeninglab.lab.execution.SequentialExecutionHarness.DEFAULT_MISMATCH_EXAMPLES); }

    public PortableFixtureVerifier(int maximumMismatchExamples) {
        if (maximumMismatchExamples < 0) throw new IllegalArgumentException("maximum mismatch examples must be nonnegative");
        this.maximumMismatchExamples = maximumMismatchExamples;
    }

    public FixtureVerificationSummary verify(java.nio.file.Path directory) throws IOException {
        PortableFixtureBundle bundle = PortableFixtureCodec.readBundle(directory);
        CompiledSnapshot snapshot;
        try {
            snapshot = new SnapshotCompiler().compile(bundle.snapshot(), bundle.datasets(), bundle.policies(), Runtime.version().toString());
        } catch (RuntimeException exception) {
            throw new IllegalArgumentException("fixture canonical data and policies could not be compiled: " + exception.getMessage(), exception);
        }
        if (!snapshot.manifest().semanticFingerprint().equals(bundle.semanticFingerprint()))
            throw new IllegalArgumentException("recompiled snapshot semantic fingerprint does not match manifest; fixture semantics are incompatible");
        ReferenceScreeningEngine engine = new ReferenceScreeningEngine(snapshot);
        long verified = 0;
        long mismatches = 0;
        long engineDifferences = 0;
        long handcrafted = 0;
        long referenceGenerated = 0;
        List<FixtureMismatch> examples = new ArrayList<>();
        long expectedOrdinal = bundle.startOrdinal();
        long end = Math.addExact(bundle.startOrdinal(), bundle.caseCount());
        try (BufferedReader reader = Files.newBufferedReader(bundle.casesFile(), StandardCharsets.UTF_8)) {
            for (; expectedOrdinal < end; expectedOrdinal++) {
                String line = reader.readLine();
                if (line == null) throw new IllegalArgumentException("cases.jsonl ended before ordinal " + expectedOrdinal);
                if (line.isBlank()) throw new IllegalArgumentException("cases.jsonl contains a blank line at ordinal " + expectedOrdinal);
                PortableFixtureCase fixtureCase;
                try { fixtureCase = PortableFixtureCodec.readCase(line, expectedOrdinal); }
                catch (RuntimeException | IOException exception) {
                    throw new IllegalArgumentException("invalid case at ordinal " + expectedOrdinal + ": " + exception.getMessage(), exception);
                }
                boolean knownPolicy = snapshot.policies().containsKey(fixtureCase.request().policy());
                if (!knownPolicy && fixtureCase.expectedOutcome().status() != screeninglab.domain.outcome.ExecutionStatus.REJECTED)
                    throw new IllegalArgumentException("case " + expectedOrdinal + " references an unknown policy but does not expect REJECTED");
                validateExpectedAttribution(fixtureCase, bundle);
                validateTruthReferences(fixtureCase, bundle);
                var actual = engine.evaluate(fixtureCase.request());
                OutcomeComparison comparison = ScreeningOutcomeComparator.compare(fixtureCase.expectedOutcome(), actual);
                if (fixtureCase.expectedOutcomeOrigin().equals("handcrafted")) handcrafted = Math.addExact(handcrafted, 1);
                else referenceGenerated = Math.addExact(referenceGenerated, 1);
                if (fixtureCase.expectedOutcomeOrigin().equals("reference-generated")
                        && comparison.expectedEngine() != null && !comparison.expectedEngine().equals(comparison.actualEngine()))
                    engineDifferences = Math.addExact(engineDifferences, 1);
                if (!comparison.equivalent()) {
                    mismatches = Math.addExact(mismatches, 1);
                    if (examples.size() < maximumMismatchExamples) examples.add(new FixtureMismatch(expectedOrdinal,
                            comparison.firstDifference(), comparison.expectedValue(), comparison.actualValue(),
                            comparison.expectedEngine(), comparison.actualEngine()));
                }
                verified = Math.addExact(verified, 1);
            }
            if (reader.readLine() != null) throw new IllegalArgumentException("cases.jsonl contains more rows than manifest caseCount");
        }
        return new FixtureVerificationSummary(mismatches == 0, verified, mismatches, engineDifferences,
                handcrafted, referenceGenerated, examples);
    }

    private static void validateExpectedAttribution(PortableFixtureCase fixtureCase, PortableFixtureBundle bundle) {
        if (!(fixtureCase.expectedOutcome().attribution() instanceof EvaluationAttribution expected)) return;
        var request = fixtureCase.request();
        if (!expected.requestId().equals(request.id()) || !expected.context().equals(request.context())
                || !expected.policy().equals(request.policy()) || !expected.snapshot().equals(bundle.snapshot()))
            throw new IllegalArgumentException("case " + fixtureCase.ordinal()
                    + " expected evaluation attribution must agree with its canonical request and manifest snapshot");
    }

    private static void validateTruthReferences(PortableFixtureCase fixtureCase, PortableFixtureBundle bundle) {
        var truth = fixtureCase.identityTruth();
        if (truth == null) return;
        if (!truth.requestId().equals(fixtureCase.request().id()))
            throw new IllegalArgumentException("case " + fixtureCase.ordinal() + " identity truth request ID does not match request");
        SanctionsDataset dataset = bundle.datasets().stream().filter(d -> d.identity().equals(truth.datasetIdentity()))
                .findFirst().orElseThrow(() -> new IllegalArgumentException("case " + fixtureCase.ordinal()
                        + " identity truth references missing dataset " + truth.datasetIdentity()));
        if (!CanonicalSanctionsFingerprint.contentFingerprint(dataset).equals(truth.datasetContentFingerprint()))
            throw new IllegalArgumentException("case " + fixtureCase.ordinal() + " identity truth dataset content fingerprint does not match");
        var requestSubjects = fixtureCase.request().subjects();
        if (requestSubjects.size() != truth.subjects().size())
            throw new IllegalArgumentException("case " + fixtureCase.ordinal() + " identity truth subject count does not match request");
        var sources = dataset.entities().stream().map(e -> e.identity()).collect(java.util.stream.Collectors.toSet());
        for (int i = 0; i < requestSubjects.size(); i++) {
            var subjectTruth = truth.subjects().get(i);
            if (!requestSubjects.get(i).id().equals(subjectTruth.subjectId()))
                throw new IllegalArgumentException("case " + fixtureCase.ordinal() + " identity truth subject order does not match request");
            for (SourceIdentity source : subjectTruth.sourceIdentities()) if (!sources.contains(source))
                throw new IllegalArgumentException("case " + fixtureCase.ordinal() + " identity truth references missing source " + source);
        }
    }
}
