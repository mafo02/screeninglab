package screeninglab;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import screeninglab.lab.session.LaboratoryConfigFile;
import screeninglab.lab.session.LaboratoryConfiguration;

class MainTest {
    @TempDir
    Path directory;

    @Test
    void noArgumentsStartsTheLineOrientedReplAndEofExitsCleanly() {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        int status = Main.run(new String[0], new ByteArrayInputStream("help\nquit\n".getBytes(StandardCharsets.UTF_8)),
                stream(out), stream(err));

        assertEquals(0, status);
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("Commands:"));
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("Goodbye."));
        assertEquals("", err.toString(StandardCharsets.UTF_8));
    }

    @Test
    void replAlsoExitsCleanlyWhenInputEndsWithoutQuit() {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        int status = Main.run(new String[0], new ByteArrayInputStream("status\n".getBytes(StandardCharsets.UTF_8)),
                stream(out), stream(new ByteArrayOutputStream()));

        assertEquals(0, status);
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("Goodbye."));
    }

    @Test
    void headlessInspectionReturnsStructuredDataAndDiagnosticsStayOnStderr() {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        int status = Main.run(new String[] {"--json", "workload", "inspect", "99"},
                new ByteArrayInputStream(new byte[0]), stream(out), stream(err));

        assertEquals(0, status);
        assertTrue(out.toString(StandardCharsets.UTF_8).startsWith("{\"format\":\"screeninglab-json-v1\""));
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("\"ordinal\":99"));
        assertFalse(out.toString(StandardCharsets.UTF_8).contains("syntheticIdentityId"));
        assertFalse(out.toString(StandardCharsets.UTF_8).contains("sourceIdentities"));
        assertEquals("", err.toString(StandardCharsets.UTF_8));
    }

    @Test
    void headlessScreenPreparesPrerequisitesAndReturnsCompleteStructuredEvidence() {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        int status = Main.run(new String[] {"--json", "screen", "42"},
                new ByteArrayInputStream(new byte[0]), stream(out), stream(err));

        String result = out.toString(StandardCharsets.UTF_8);
        assertEquals(0, status);
        assertTrue(result.startsWith("{\"format\":\"screeninglab-json-v1\",\"command\":\"screen\""));
        assertTrue(result.contains("\"status\":\"COMPLETED\""));
        assertTrue(result.contains("\"decision\":"));
        assertTrue(result.contains("\"engineName\":\"reference-screening-engine\""));
        assertTrue(result.contains("\"subjectName\":"));
        assertTrue(result.contains("\"listedName\":"));
        assertFalse(result.contains("syntheticIdentityId"));
        assertFalse(result.contains("sourceIdentities"));
        assertEquals("", err.toString(StandardCharsets.UTF_8));
    }

    @Test
    void headlessScreenRejectsBadOrdinalsAsCommandErrors() {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        int status = Main.run(new String[] {"--json", "screen", "100"},
                new ByteArrayInputStream(new byte[0]), stream(out), stream(err));
        assertEquals(2, status);
        assertEquals("", out.toString(StandardCharsets.UTF_8));
        assertTrue(err.toString(StandardCharsets.UTF_8).contains("request ordinal out of range"));
    }

    @Test
    void rejectedScreeningOutcomeIsAResultNotAHeadlessUsageError() throws Exception {
        Path config = directory.resolve("unknown-policy.properties");
        LaboratoryConfigFile.write(config,
                LaboratoryConfiguration.defaults().withValue("workload.policy-id", "unknown-policy"), false);
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        int status = Main.run(new String[] {"--config", config.toString(), "--json", "screen", "0"},
                new ByteArrayInputStream(new byte[0]), stream(out), stream(err));

        assertEquals(0, status);
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("\"status\":\"REJECTED\""));
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("\"kind\":\"unavailable\""));
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("unknown-policy:1"));
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("\"findings\":[]"));
        assertEquals("", err.toString(StandardCharsets.UTF_8));
    }

    @Test
    void invalidHeadlessCommandHasNonzeroStatusAndNoStackTrace() {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        int status = Main.run(new String[] {"not-a-command"}, new ByteArrayInputStream(new byte[0]),
                stream(out), stream(err));

        assertEquals(2, status);
        assertEquals("", out.toString(StandardCharsets.UTF_8));
        assertTrue(err.toString(StandardCharsets.UTF_8).contains("unknown command"));
        assertFalse(err.toString(StandardCharsets.UTF_8).contains("at screeninglab"));
    }

    @Test
    void explicitConfigurationSupportsHeadlessDatasetAndTruthPreparation() throws Exception {
        Path config = directory.resolve("laboratory.properties");
        LaboratoryConfigFile.write(config, LaboratoryConfiguration.defaults(), false);
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        int status = Main.run(new String[] {"--config", config.toString(), "--json", "truth", "inspect", "42"},
                new ByteArrayInputStream(new byte[0]), stream(out), stream(err));

        assertEquals(0, status);
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("\"command\":\"truth inspect\""));
        assertFalse(out.toString(StandardCharsets.UTF_8).contains("\"request\":"));
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("\"syntheticIdentityId\""));
        assertEquals("", err.toString(StandardCharsets.UTF_8));
    }

    @Test
    void headlessPolicyNormalizationAndSnapshotCommandsAreStructured() {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();
        int normalized = Main.run(new String[] {"--json", "compare", "NFC_LOWER_ROOT", "Straße", "STRASSE"},
                new ByteArrayInputStream(new byte[0]), stream(out), stream(err));
        assertEquals(0, normalized);
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("\"equal\":false"));
        out.reset(); err.reset();
        int compiled = Main.run(new String[] {"--json", "snapshot", "summary"},
                new ByteArrayInputStream(new byte[0]), stream(out), stream(err));
        assertEquals(0, compiled);
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("\"semanticFingerprint\":"));
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("\"preparedNameCount\":600"));
        assertEquals("", err.toString(StandardCharsets.UTF_8));
    }

    @Test
    void helpIsHeadlessAndDocumentsJsonAndConfiguration() {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        int status = Main.run(new String[] {"--help"}, new ByteArrayInputStream(new byte[0]),
                stream(out), stream(new ByteArrayOutputStream()));

        assertEquals(0, status);
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("--config FILE"));
        assertTrue(out.toString(StandardCharsets.UTF_8).contains("screeninglab-json-v1"));
    }

    private static PrintStream stream(ByteArrayOutputStream bytes) {
        return new PrintStream(bytes, true, StandardCharsets.UTF_8);
    }
}
