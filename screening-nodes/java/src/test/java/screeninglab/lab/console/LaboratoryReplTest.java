package screeninglab.lab.console;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import screeninglab.lab.session.LaboratorySession;

class LaboratoryReplTest {
    @TempDir
    Path directory;

    @Test
    void tokenizerSupportsQuotedPathsAndRejectsUnterminatedQuotes() {
        assertEquals(java.util.List.of("config", "save", "/tmp/a b.properties"),
                LaboratoryRepl.tokenize("config save \"/tmp/a b.properties\""));
        assertEquals(java.util.List.of("echo", "a \"quote\""),
                LaboratoryRepl.tokenize("echo \"a \\\"quote\\\"\""));
        assertTrue(org.junit.jupiter.api.Assertions.assertThrows(IllegalArgumentException.class,
                () -> LaboratoryRepl.tokenize("config load \"unfinished path")).getMessage().contains("unterminated"));
        assertTrue(org.junit.jupiter.api.Assertions.assertThrows(IllegalArgumentException.class,
                () -> LaboratoryRepl.tokenize("config load \"file\"suffix")).getMessage().contains("characters after"));
    }

    @Test
    void scriptedSessionExercisesAllInspectionFlowsAndRecoversFromErrors() throws Exception {
        Path config = directory.resolve("path with spaces/laboratory.properties");
        Path badConfig = directory.resolve("bad.properties");
        Files.writeString(badConfig, "schema.version=1\nunknown.key=reject\n");
        String input = String.join("\n",
                "help workload",
                "status",
                "dataset generate",
                "dataset summary",
                "dataset inspect 0",
                "policy list",
                "policy validate",
                "normalize NFC_LOWER_ROOT \"Straße\"",
                "compare NFC_LOWER_ROOT \"Straße\" STRASSE",
                "snapshot compile",
                "snapshot summary",
                "snapshot inspect NFC_LOWER_ROOT 0",
                "workload prepare",
                "engine prepare",
                "engine summary",
                "screen 99",
                "run 0 2",
                "fixtures verify docs/conformance/handcrafted",
                "fixtures export \"" + directory.resolve("repl bundle") + "\" 0 2",
                "fixtures verify \"" + directory.resolve("repl bundle") + "\"",
                "workload summary",
                "workload inspect 99",
                "truth inspect 99",
                "population inspect 999",
                "config save \"" + config + "\"",
                "config set population.seed 999",
                "status",
                "config load \"" + badConfig + "\"",
                "config show",
                "workload summary",
                "unknown-command",
                "config reset",
                "status",
                "quit",
                "");
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        ByteArrayOutputStream err = new ByteArrayOutputStream();

        int status = new LaboratoryRepl(new LaboratorySession()).run(
                new ByteArrayInputStream(input.getBytes(StandardCharsets.UTF_8)), stream(out), stream(err));

        String output = out.toString(StandardCharsets.UTF_8);
        String errors = err.toString(StandardCharsets.UTF_8);
        assertEquals(0, status);
        assertTrue(output.contains("Dataset lab-dataset v1"));
        assertTrue(output.contains("Record 0"));
        assertTrue(output.contains("synthetic-policy:1"));
        assertTrue(output.contains("Policies valid"));
        assertTrue(output.contains("Comparison: different"));
        assertTrue(output.contains("Snapshot lab-snapshot:"));
        assertTrue(output.contains("Prepared record 0"));
        assertTrue(output.contains("Engine reference-screening-engine:1"));
        assertTrue(output.contains("Request 99 -> COMPLETED"));
        assertTrue(output.contains("Run COMPLETE for ordinals 0..1"));
        assertTrue(output.contains("Fixture verification PASSED"));
        assertTrue(output.contains("Published 2 fixture cases"));
        assertTrue(output.contains("Attribution: request lab-workload/request/99"));
        assertTrue(output.contains("Workload lab-workload: 100 requests"));
        assertTrue(output.contains("Request 99"));
        assertTrue(output.contains("Truth for request"));
        assertTrue(output.contains("999 ORGANISATION"));
        assertTrue(output.contains("population.seed=999"));
        assertTrue(output.contains("not generated"));
        assertTrue(output.contains("Restored default configuration"));
        assertTrue(Files.exists(config));
        assertTrue(errors.contains("unknown configuration key"));
        assertTrue(errors.contains("no prepared workload"));
        assertTrue(errors.contains("unknown command"));
        assertFalse(output.contains("java.lang."));
        assertFalse(errors.contains("at screeninglab"));
    }

    private static PrintStream stream(ByteArrayOutputStream bytes) {
        return new PrintStream(bytes, true, StandardCharsets.UTF_8);
    }
}
