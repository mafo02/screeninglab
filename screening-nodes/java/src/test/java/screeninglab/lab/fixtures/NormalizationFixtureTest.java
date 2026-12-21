package screeninglab.lab.fixtures;

import static org.junit.jupiter.api.Assertions.assertEquals;

import java.nio.file.Files;
import java.nio.file.Path;
import org.junit.jupiter.api.Test;
import screeninglab.normalization.NormalizationMode;

class NormalizationFixtureTest {
    @Test
    void checksPortableUnicodeCompatibilityRowsAgainstExistingVersionedSemantics() throws Exception {
        int cases = 0;
        for (String line : Files.readAllLines(Path.of("docs/conformance/normalization.jsonl"))) {
            var row = FixtureJson.object(FixtureJson.parse(line), "normalization case",
                    "original", "mode", "version", "comparison", "blank");
            FixtureJson.required(row, "normalization case", "original", "mode", "version", "comparison", "blank");
            String original = FixtureJson.text(row.get("original"), "original");
            NormalizationMode mode = NormalizationMode.valueOf(FixtureJson.text(row.get("mode"), "mode"));
            assertEquals(mode.version(), FixtureJson.text(row.get("version"), "version"));
            assertEquals(FixtureJson.text(row.get("comparison"), "comparison"), mode.normalize(original));
            assertEquals(FixtureJson.bool(row.get("blank"), "blank"), mode.normalize(original).isBlank());
            cases++;
        }
        assertEquals(13, cases);
    }
}
