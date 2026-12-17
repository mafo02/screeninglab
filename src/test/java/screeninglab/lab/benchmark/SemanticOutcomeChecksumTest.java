package screeninglab.lab.benchmark;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.BufferedReader;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import org.junit.jupiter.api.Test;
import screeninglab.control.compilation.SnapshotCompiler;
import screeninglab.domain.outcome.ExecutionStatus;
import screeninglab.lab.fixtures.PortableFixtureCodec;

class SemanticOutcomeChecksumTest {
    @Test
    void matchesIndependentlyCalculatedM15ConformanceVector() throws Exception {
        Path fixturePath = Path.of("docs/conformance/handcrafted");
        var fixture = PortableFixtureCodec.readBundle(fixturePath);
        var snapshot = new SnapshotCompiler().compile(fixture.snapshot(), fixture.datasets(), fixture.policies(), "test-runtime");
        assertEquals(fixture.semanticFingerprint(), snapshot.manifest().semanticFingerprint());

        SemanticOutcomeChecksum checksum = new SemanticOutcomeChecksum(fixture.caseCount(), snapshot);
        ArrayList<screeninglab.lab.fixtures.PortableFixtureCase> rows = new ArrayList<>();
        try (BufferedReader reader = Files.newBufferedReader(fixture.casesFile(), StandardCharsets.UTF_8)) {
            String line;
            long ordinal = fixture.startOrdinal();
            while ((line = reader.readLine()) != null) rows.add(PortableFixtureCodec.readCase(line, ordinal++));
        }
        assertEquals(10, rows.size());
        assertEquals(ExecutionStatus.COMPLETED, rows.get(4).expectedOutcome().status());
        assertEquals(2, rows.get(4).expectedOutcome().findings().getFirst().evidence().size());
        assertEquals(ExecutionStatus.REJECTED, rows.get(8).expectedOutcome().status());
        assertEquals(ExecutionStatus.REJECTED, rows.get(9).expectedOutcome().status());
        for (var row : rows) checksum.accept(row.ordinal(), row.request(), row.expectedOutcome());

        assertEquals("d24e646feb1392d8db15dacd8ef1dac5e943ad8157415bcdf5886d69873ac3e5", checksum.finishHex());
        assertTrue(rows.get(8).request().policy().policyId().equals("unknown-policy"));
        assertEquals(rows.get(9).request().subjects().get(0).id(), rows.get(9).request().subjects().get(1).id());
    }
}
