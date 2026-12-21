package screeninglab.lab.session;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardOpenOption;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

class LaboratoryConfigFileTest {
    @TempDir
    Path directory;

    @Test
    void saveLoadRoundTripPreservesAllGenerationInputsAndOutputs() throws IOException {
        LaboratoryConfiguration configuration = LaboratoryConfiguration.defaults();
        Path file = directory.resolve("lab.properties");
        LaboratoryConfigFile.write(file, configuration, false);
        LaboratoryConfiguration loaded = LaboratoryConfigFile.read(file);

        assertEquals(configuration, loaded);
        assertFalse(Files.readString(file).contains("workload.requests="));
        LaboratorySession first = new LaboratorySession(configuration);
        LaboratorySession second = new LaboratorySession(loaded);
        first.generateDataset();
        second.generateDataset();
        first.prepareWorkload();
        second.prepareWorkload();
        assertEquals(first.dataset().contentFingerprint(), second.dataset().contentFingerprint());
        assertEquals(first.workload().requestAt(99), second.workload().requestAt(99));
    }

    @Test
    void versionOneConfigurationMigratesToDocumentedDefaultPolicies() throws IOException {
        java.util.TreeMap<String, String> old = new java.util.TreeMap<>(LaboratoryConfigFile.values(LaboratoryConfiguration.defaults()));
        old.keySet().removeIf(key -> key.startsWith("policy.") || key.equals("snapshot.id"));
        old.put("schema.version", "1");
        Path file = directory.resolve("v1.properties");
        Files.writeString(file, old.entrySet().stream().map(e -> e.getKey() + "=" + e.getValue())
                .collect(java.util.stream.Collectors.joining("\n")));
        LaboratoryConfiguration migrated = LaboratoryConfigFile.read(file);
        assertEquals("lab-snapshot", migrated.snapshotId());
        assertEquals(2, migrated.policies().size());
        assertEquals("NFC_LOWER_ROOT", migrated.policies().get(0).normalizationMode().name());
    }

    @Test
    void defaultSaveNeverOverwritesWithoutExplicitForce() throws IOException {
        Path file = directory.resolve("lab.properties");
        LaboratoryConfigFile.write(file, LaboratoryConfiguration.defaults(), false);
        String oldContent = Files.readString(file);

        assertThrows(IOException.class,
                () -> LaboratoryConfigFile.write(file, LaboratoryConfiguration.defaults(), false));
        assertEquals(oldContent, Files.readString(file));

        LaboratoryConfiguration changed = LaboratoryConfiguration.defaults().withValue("population.seed", "999");
        LaboratoryConfigFile.write(file, changed, true);
        assertEquals(changed, LaboratoryConfigFile.read(file));
        assertNotEquals(oldContent, Files.readString(file));
    }

    @Test
    void unknownKeysUnsupportedVersionsAndMissingFieldsAreRejected() throws IOException {
        Path file = directory.resolve("invalid.properties");
        Files.writeString(file, "schema.version=1\nunknown.key=value\n");
        assertTrue(assertThrows(IllegalArgumentException.class,
                () -> LaboratoryConfigFile.read(file)).getMessage().contains("unknown configuration key"));

        Files.writeString(file, "schema.version=99\n");
        assertTrue(assertThrows(IllegalArgumentException.class,
                () -> LaboratoryConfigFile.read(file)).getMessage().contains("unsupported configuration schema"));

        Files.writeString(file, "schema.version=1\n");
        assertTrue(assertThrows(IllegalArgumentException.class,
                () -> LaboratoryConfigFile.read(file)).getMessage().contains("missing or blank"));
    }

    @Test
    void malformedScenarioTotalAndUnsupportedGeneratorAreRejected() throws IOException {
        Path file = directory.resolve("lab.properties");
        LaboratoryConfigFile.write(file, LaboratoryConfiguration.defaults(), false);
        String properties = Files.readString(file);
        Files.writeString(file, properties.replace("workload.scenario.clean-negative=23",
                "workload.scenario.clean-negative=-1"));
        assertThrows(IllegalArgumentException.class, () -> LaboratoryConfigFile.read(file));

        Files.writeString(file, properties.replace("population-v1", "population-v999"),
                StandardOpenOption.TRUNCATE_EXISTING, StandardOpenOption.WRITE);
        assertTrue(assertThrows(IllegalArgumentException.class,
                () -> LaboratoryConfigFile.read(file)).getMessage().contains("unsupported population.generator-version"));
    }

    @Test
    void oversizedConfigurationFileIsRejectedBeforeParsing() throws IOException {
        Path file = directory.resolve("oversized.properties");
        Files.writeString(file, "x".repeat(Math.toIntExact(LaboratoryConfigFile.MAX_CONFIG_BYTES + 1)));

        assertTrue(assertThrows(IllegalArgumentException.class,
                () -> LaboratoryConfigFile.read(file)).getMessage().contains("exceeds"));
    }
}
