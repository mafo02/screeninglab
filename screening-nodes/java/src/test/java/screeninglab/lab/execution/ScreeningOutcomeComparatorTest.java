package screeninglab.lab.execution;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.nio.file.Path;
import org.junit.jupiter.api.Test;
import screeninglab.lab.fixtures.PortableFixtureCodec;

class ScreeningOutcomeComparatorTest {
    @Test
    void comparesFullHandcraftedSemanticsAndReportsFirstEvidencePathWithValues() throws Exception {
        Path bundle = Path.of("docs/conformance/handcrafted");
        var fixture = PortableFixtureCodec.readCase(Files.firstLine(bundle.resolve("cases.jsonl")), 0);
        var expected = fixture.expectedOutcome();
        var findings = expected.findings();
        var reordered = new screeninglab.domain.outcome.ScreeningOutcome(expected.status(), expected.decision(), expected.attribution(),
                java.util.List.of(findings.get(1), findings.get(0)));
        OutcomeComparison difference = ScreeningOutcomeComparator.compare(expected, reordered);
        assertFalse(difference.equivalent());
        assertEquals("$.findings[0].sourceIdentity", difference.firstDifference());
        assertTrue(difference.expectedValue().contains("source-a"));
        assertTrue(difference.actualValue().contains("source-b"));

        var sameSemanticsDifferentEngine = new screeninglab.domain.outcome.ScreeningOutcome(expected.status(), expected.decision(),
                new screeninglab.domain.outcome.EvaluationAttribution(
                        ((screeninglab.domain.outcome.EvaluationAttribution) expected.attribution()).requestId(),
                        ((screeninglab.domain.outcome.EvaluationAttribution) expected.attribution()).context(),
                        ((screeninglab.domain.outcome.EvaluationAttribution) expected.attribution()).policy(),
                        ((screeninglab.domain.outcome.EvaluationAttribution) expected.attribution()).snapshot(),
                        new screeninglab.domain.identity.EngineIdentity("other", "7")), expected.findings());
        OutcomeComparison equivalent = ScreeningOutcomeComparator.compare(expected, sameSemanticsDifferentEngine);
        assertTrue(equivalent.equivalent());
        assertEquals("handcrafted-oracle:1", equivalent.expectedEngine());
        assertEquals("other:7", equivalent.actualEngine());
    }

    private static final class Files {
        static String firstLine(Path path) throws Exception {
            try (var reader = java.nio.file.Files.newBufferedReader(path)) { return reader.readLine(); }
        }
    }
}
