package screeninglab.control.compilation;

import static org.junit.jupiter.api.Assertions.*;
import com.fasterxml.jackson.core.JsonFactory;
import com.fasterxml.jackson.core.JsonParser;
import com.fasterxml.jackson.core.JsonToken;
import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Map;
import java.util.List;
import java.util.Set;
import org.junit.jupiter.api.Test;
import screeninglab.domain.identity.AttributeProvenance;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.domain.sanctions.Designation;
import screeninglab.domain.sanctions.ListedEntity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.normalization.NormalizationMode;
import screeninglab.prepared.CompiledSnapshot;

class SnapshotCompilerTest {
    private final SnapshotCompiler compiler = new SnapshotCompiler();
    private final DatasetIdentity id = new DatasetIdentity("fixture", "7");
    private final SanctionsDataset dataset = fixture("Åke", "source-1");

    @SuppressWarnings("unchecked")
    @Test void matchesSharedJava27UnicodeAndSemanticFingerprintVectors() throws Exception {
        Path vectorPath = Path.of("").toAbsolutePath();
        while (vectorPath != null && !Files.isRegularFile(vectorPath.resolve("contracts/control-set/examples/semantic-vectors.json"))) {
            vectorPath = vectorPath.getParent();
        }
        assertNotNull(vectorPath, "shared Control Set semantic vectors not found from test working directory");
        Map<String, Object> vectors;
        try (JsonParser parser = new JsonFactory().createParser(vectorPath.resolve("contracts/control-set/examples/semantic-vectors.json").toFile())) {
            parser.nextToken();
            vectors = (Map<String, Object>) readJson(parser);
        }
        assertEquals("17.0.0", vectors.get("unicodeVersion"));
        for (Map<String, Object> vector : vectorObjects(vectors, "normalizationVectors")) {
            assertEquals(vector.get("java27Normalized"),
                    NormalizationMode.NFC_LOWER_ROOT.normalize((String) vector.get("input")), (String) vector.get("name"));
        }
        for (Map<String, Object> vector : vectorObjects(vectors, "permittedNFCNameVectors")) {
            String actual = NormalizationMode.NFC_LOWER_ROOT.normalize((String) vector.get("input"));
            assertEquals(vector.get("java27Normalized"), actual, "permitted U+" + vector.get("codePoint"));
            assertEquals(vector.get("goUnicode17Normalized"), actual, "permitted U+" + vector.get("codePoint"));
        }
        for (Map<String, Object> vector : vectorObjects(vectors, "fingerprintVectors")) {
            DatasetIdentity datasetId = new DatasetIdentity("fixture-dataset", "1");
            List<IdentityName> names = new java.util.ArrayList<>();
            List<String> nameValues = (List<String>) vector.get("nameValues");
            for (int i = 0; i < nameValues.size(); i++) {
                names.add(new IdentityName(nameValues.get(i),
                        new AttributeProvenance("source-a", "record-a", "name-" + i)));
            }
            SanctionsDataset vectorDataset = new SanctionsDataset(datasetId, List.of(new ListedEntity(
                    new SourceIdentity("test-authority", "source-a", "record-a"), names, List.of())));
            SubjectRole debtor = new SubjectRole("debtor");
            ScreeningProfile vectorPolicy = new ScreeningProfile(new PolicyReference("fixture-policy", "1"),
                    Set.of(debtor), Set.of(debtor), List.of(datasetId), Set.of(MatchingStrategy.EXACT_NAME),
                    NormalizationMode.valueOf((String) vector.get("normalizationMode")));
            String actual = compiler.compile(new SnapshotIdentity("vector", "1"), List.of(vectorDataset),
                    List.of(vectorPolicy), "vector").manifest().semanticFingerprint();
            assertEquals(vector.get("java27SemanticFingerprint"), actual, (String) vector.get("name"));
            if ((Boolean) vector.get("acceptedByGoRepository")) {
                assertEquals(vector.get("goUnicode17SemanticFingerprint"), actual, (String) vector.get("name"));
            }
        }
    }

    @SuppressWarnings("unchecked")
    private static List<Map<String, Object>> vectorObjects(Map<String, Object> vectors, String key) {
        return (List<Map<String, Object>>) vectors.get(key);
    }

    private static Object readJson(JsonParser parser) throws IOException {
        return switch (parser.currentToken()) {
            case START_OBJECT -> {
                Map<String, Object> object = new java.util.LinkedHashMap<>();
                while (parser.nextToken() != JsonToken.END_OBJECT) {
                    String field = parser.currentName();
                    parser.nextToken();
                    object.put(field, readJson(parser));
                }
                yield object;
            }
            case START_ARRAY -> {
                List<Object> array = new ArrayList<>();
                while (parser.nextToken() != JsonToken.END_ARRAY) array.add(readJson(parser));
                yield array;
            }
            case VALUE_STRING -> parser.getText();
            case VALUE_TRUE -> true;
            case VALUE_FALSE -> false;
            case VALUE_NUMBER_INT -> parser.getLongValue();
            case VALUE_NUMBER_FLOAT -> parser.getDoubleValue();
            case VALUE_NULL -> null;
            default -> throw new IOException("unexpected JSON token " + parser.currentToken());
        };
    }

    @Test void sharesImmutableDatasetByIdentityAndModeAndSeparatesModes() {
        ScreeningProfile nfc = profile("nfc", NormalizationMode.NFC_LOWER_ROOT, id);
        ScreeningProfile nfc2 = profile("nfc2", NormalizationMode.NFC_LOWER_ROOT, id);
        ScreeningProfile identity = profile("identity", NormalizationMode.IDENTITY, id);
        CompiledSnapshot result = compile(List.of(dataset), List.of(nfc, nfc2, identity), "runtime-a");
        assertSame(result.policy(nfc.identity()).datasets().get(0), result.policy(nfc2.identity()).datasets().get(0));
        assertSame(result.policy(new PolicyReference("nfc", "1")), result.policy(nfc.identity()));
        assertThrows(IllegalArgumentException.class, () -> result.policy(new PolicyReference("nfc", "2")));
        assertNotSame(result.policy(nfc.identity()).datasets().get(0), result.policy(identity.identity()).datasets().get(0));
        assertEquals("åke", result.policy(nfc.identity()).datasets().get(0).entities().get(0).names().get(0).comparisonValue());
        assertEquals("Åke", result.policy(identity.identity()).datasets().get(0).entities().get(0).names().get(0).original().value());
        assertSame(dataset.entities().get(0), result.policy(nfc.identity()).datasets().get(0).entities().get(0).original());
        assertEquals(dataset.entities().get(0).names().get(0).provenance(),
                result.policy(nfc.identity()).datasets().get(0).entities().get(0).names().get(0).original().provenance());
        assertThrows(UnsupportedOperationException.class, () -> result.datasets().clear());
        assertThrows(UnsupportedOperationException.class, () -> result.policy(nfc.identity()).datasets().clear());
        assertThrows(UnsupportedOperationException.class, () -> result.datasets().get(0).entities().clear());
    }

    @Test void semanticFingerprintIsDeterministicAndExcludesOperationalMetadata() {
        ScreeningProfile p = profile("p", NormalizationMode.IDENTITY, id);
        var a = compile(List.of(dataset), List.of(p), "runtime-a");
        var b = compile(List.of(dataset), List.of(p), "runtime-b");
        assertEquals(a.manifest().semanticFingerprint(), b.manifest().semanticFingerprint());
        assertNotEquals(a.manifest().javaRuntimeVersion(), b.manifest().javaRuntimeVersion());
        var otherIdentity = compiler.compile(new SnapshotIdentity("different-logical-id", "different-version"),
                List.of(dataset), List.of(p), "runtime-a");
        assertEquals(a.manifest().semanticFingerprint(), otherIdentity.manifest().semanticFingerprint());
        assertNotEquals(a.manifest().semanticFingerprint(),
                compile(List.of(dataset), List.of(profile("p", NormalizationMode.NFC_LOWER_ROOT, id)), "runtime-a")
                        .manifest().semanticFingerprint());
        assertEquals("1", a.manifest().compilerVersion());
        assertEquals(1, a.manifest().datasets().size());
        assertEquals(1, a.manifest().policies().size());
        assertEquals("1", a.manifest().policies().get(0).matchingSemanticsVersion());
        assertEquals("IDENTITY", a.manifest().policies().get(0).normalizationMode());
        SubjectRole debtor = new SubjectRole("debtor");
        SubjectRole creditor = new SubjectRole("creditor");
        ScreeningProfile orderA = new ScreeningProfile(new PolicyReference("ordered", "1"),
                new java.util.LinkedHashSet<>(List.of(debtor, creditor)), Set.of(debtor), List.of(id),
                Set.of(MatchingStrategy.EXACT_NAME), NormalizationMode.IDENTITY);
        ScreeningProfile orderB = new ScreeningProfile(new PolicyReference("ordered", "1"),
                new java.util.LinkedHashSet<>(List.of(creditor, debtor)), Set.of(debtor), List.of(id),
                Set.of(MatchingStrategy.EXACT_NAME), NormalizationMode.IDENTITY);
        assertEquals(compile(List.of(dataset), List.of(orderA), "runtime").manifest().semanticFingerprint(),
                compile(List.of(dataset), List.of(orderB), "runtime").manifest().semanticFingerprint());
        var changed = compile(List.of(fixture("Åke", "source-2")), List.of(p), "runtime-a");
        assertNotEquals(a.manifest().semanticFingerprint(), changed.manifest().semanticFingerprint());
    }

    @Test void accumulatesConfigurationErrorsAndRejectsSelectedRecordsWithoutNames() {
        ScreeningProfile bad = new ScreeningProfile(new PolicyReference("bad", "1"), Set.of(),
                Set.of(new SubjectRole("debtor")), List.of(new DatasetIdentity("missing", "1")), Set.of(),
                NormalizationMode.IDENTITY);
        CompilationException exception = assertThrows(CompilationException.class,
                () -> compile(List.of(dataset), List.of(bad), "runtime"));
        assertTrue(exception.diagnostics().size() >= 4);
        SanctionsDataset noNames = new SanctionsDataset(id, List.of(new ListedEntity(
                new SourceIdentity("auth", "src", "empty"), List.of(), List.of())));
        assertThrows(CompilationException.class, () -> compile(List.of(noNames), List.of(profile("p", NormalizationMode.IDENTITY, id)), "runtime"));
    }

    @Test void rejectsOverlappingSelectedSourceRecords() {
        DatasetIdentity secondId = new DatasetIdentity("fixture-two", "1");
        SanctionsDataset second = new SanctionsDataset(secondId, dataset.entities());
        ScreeningProfile overlap = new ScreeningProfile(new PolicyReference("overlap", "1"), Set.of(new SubjectRole("debtor")),
                Set.of(new SubjectRole("debtor")), List.of(id, secondId), Set.of(MatchingStrategy.EXACT_NAME), NormalizationMode.IDENTITY);
        assertTrue(assertThrows(CompilationException.class, () -> compile(List.of(dataset, second), List.of(overlap), "runtime"))
                .getMessage().contains("overlapping source identity"));
    }

    @Test void rejectsDuplicateIdentitiesAndNameBoundBeforePreparation() {
        ScreeningProfile policy = profile("p", NormalizationMode.IDENTITY, id);
        assertTrue(assertThrows(CompilationException.class,
                () -> compile(List.of(dataset, dataset), List.of(policy), "runtime"))
                .getMessage().contains("duplicate dataset identity"));
        assertTrue(assertThrows(CompilationException.class,
                () -> compile(List.of(dataset), List.of(policy, policy), "runtime"))
                .getMessage().contains("duplicate policy identity"));
        IdentityName name = dataset.entities().get(0).names().get(0);
        ListedEntity large = new ListedEntity(new SourceIdentity("authority", "source", "large"),
                java.util.Collections.nCopies((int) SnapshotCompiler.MAX_PREPARED_NAMES + 1, name), List.of());
        SanctionsDataset oversized = new SanctionsDataset(id, List.of(large));
        assertTrue(assertThrows(CompilationException.class,
                () -> compile(List.of(oversized), List.of(profile("large", NormalizationMode.IDENTITY, id)), "runtime"))
                .getMessage().contains("aggregate prepared-name count exceeds limit"));
        List<ScreeningProfile> tooManyPolicies = java.util.stream.IntStream.range(0, SnapshotCompiler.MAX_POLICIES + 1)
                .mapToObj(i -> profile("p" + i, NormalizationMode.IDENTITY, id)).toList();
        assertTrue(assertThrows(CompilationException.class,
                () -> compile(List.of(dataset), tooManyPolicies, "runtime")).getMessage().contains("policy count exceeds limit"));
    }

    @Test void compilesRepresentativeBoundedCanonicalDataset() {
        List<ListedEntity> records = java.util.stream.IntStream.range(0, 10_000).mapToObj(i -> new ListedEntity(
                new SourceIdentity("authority", "source", "record-" + i),
                List.of(new IdentityName("name-" + i, new AttributeProvenance("source", "record-" + i, "name"))),
                List.of())).toList();
        SanctionsDataset larger = new SanctionsDataset(id, records);
        CompiledSnapshot result = compile(List.of(larger), List.of(profile("large", NormalizationMode.IDENTITY, id)), "runtime");
        assertEquals(10_000, result.preparedNameCount());
        assertEquals(10_000, result.datasets().get(0).entities().size());
    }

    private CompiledSnapshot compile(List<SanctionsDataset> datasets, List<ScreeningProfile> profiles, String runtime) {
        return compiler.compile(new SnapshotIdentity("test", "version"), datasets, profiles, runtime);
    }
    static ScreeningProfile profile(String name, NormalizationMode mode, DatasetIdentity id) {
        SubjectRole debtor = new SubjectRole("debtor");
        return new ScreeningProfile(new PolicyReference(name, "1"), Set.of(debtor), Set.of(debtor), List.of(id),
                Set.of(MatchingStrategy.EXACT_NAME), mode);
    }
    static SanctionsDataset fixture(String name, String record) {
        return new SanctionsDataset(new DatasetIdentity("fixture", "7"), List.of(new ListedEntity(
                new SourceIdentity("authority", "source", record),
                List.of(new IdentityName(name, new AttributeProvenance("source", record, "name"))),
                List.of(new Designation("programme", "value")))));
    }
}
