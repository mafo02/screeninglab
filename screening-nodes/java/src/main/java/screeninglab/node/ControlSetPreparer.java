package screeninglab.node;

import java.io.IOException;
import java.nio.charset.CharacterCodingException;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.HexFormat;
import java.util.List;
import java.util.Map;
import java.util.Set;
import screeninglab.control.compilation.SnapshotCompiler;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.lab.fixtures.FixtureJson;
import screeninglab.lab.fixtures.PortableFixtureCodec;
import screeninglab.prepared.CompiledSnapshot;
import screeninglab.screening.reference.ReferenceScreeningEngine;

/** Validates canonical artifact bytes through M1 representations before publication. */
public final class ControlSetPreparer {
    private static final String MANIFEST_SCHEMA = "screeninglab-control-set-manifest-v1";
    private static final String FINGERPRINT_ALGORITHM = "screeninglab-compiled-snapshot-semantics-v1";
    private final ControlSetRepositoryClient repository;

    public ControlSetPreparer(ControlSetRepositoryClient repository) { this.repository = repository; }

    public PreparedControlSet prepare(ControlSetReference reference) {
        Map<String, byte[]> artifacts = repository.retrieve(reference);
        byte[] manifestBytes = artifacts.get("manifest.json");
        if (!sha256(manifestBytes).equals(reference.manifestSha256()))
            throw integrity("manifest SHA-256 does not match requested reference");
        try {
            Map<String, Object> manifest = object(FixtureJson.parse(decode(manifestBytes)), "manifest");
            exactKeys(manifest, Set.of("schemaVersion", "identity", "semanticFingerprint", "semanticFingerprintAlgorithm",
                    "requiredSemanticCapabilities", "payloads", "counts", "publicationProvenance"), "manifest");
            if (!MANIFEST_SCHEMA.equals(text(manifest.get("schemaVersion"), "manifest.schemaVersion")))
                throw invalid("unsupported Control Set manifest schema");
            Map<String, Object> identity = object(manifest.get("identity"), "manifest.identity");
            exactKeys(identity, Set.of("id", "version"), "manifest.identity");
            if (!reference.id().equals(text(identity.get("id"), "manifest.identity.id"))
                    || !reference.version().equals(text(identity.get("version"), "manifest.identity.version")))
                throw invalid("manifest identity does not match requested reference");
            String fingerprint = text(manifest.get("semanticFingerprint"), "manifest.semanticFingerprint");
            if (!reference.semanticFingerprint().equals(fingerprint)) throw invalid("manifest fingerprint does not match requested reference");
            if (!FINGERPRINT_ALGORITHM.equals(text(manifest.get("semanticFingerprintAlgorithm"), "manifest.semanticFingerprintAlgorithm")))
                throw invalid("unsupported semantic fingerprint algorithm");

            byte[] datasetsBytes = artifacts.get("datasets.json");
            byte[] policiesBytes = artifacts.get("policies.json");
            Map<String, Object> payloads = object(manifest.get("payloads"), "manifest.payloads");
            exactKeys(payloads, Set.of("datasets.json", "policies.json"), "manifest.payloads");
            long datasetCount = validatePayload(payloads.get("datasets.json"), "datasets.json", datasetsBytes,
                    PortableFixtureCodec.DATASET_PAYLOAD_SCHEMA);
            long policyCount = validatePayload(payloads.get("policies.json"), "policies.json", policiesBytes,
                    PortableFixtureCodec.POLICY_PAYLOAD_SCHEMA);
            PortableFixtureCodec.CanonicalPayloads canonical = PortableFixtureCodec.readCanonicalPayloads(datasetsBytes, policiesBytes);
            if (datasetCount != canonical.datasets().size() || policyCount != canonical.policies().size())
                throw invalid("declared payload count does not match canonical payload");
            Map<String, Object> counts = object(manifest.get("counts"), "manifest.counts");
            exactKeys(counts, Set.of("datasets", "policies", "sourceRecords", "nameOccurrences"), "manifest.counts");
            if (integer(counts.get("datasets"), "counts.datasets") != canonical.datasets().size()
                    || integer(counts.get("policies"), "counts.policies") != canonical.policies().size())
                throw invalid("manifest dataset or policy count does not match payload");
            long records = canonical.datasets().stream().mapToLong(data -> data.entities().size()).sum();
            long names = canonical.datasets().stream().flatMap(data -> data.entities().stream()).mapToLong(e -> e.names().size()).sum();
            if (integer(counts.get("sourceRecords"), "counts.sourceRecords") != records
                    || integer(counts.get("nameOccurrences"), "counts.nameOccurrences") != names)
                throw invalid("manifest source or name count does not match payload");
            Map<String, Object> provenance = object(manifest.get("publicationProvenance"), "manifest.publicationProvenance");
            exactKeys(provenance, Set.of("kind", "sourceReference"), "manifest.publicationProvenance");
            text(provenance.get("kind"), "manifest.publicationProvenance.kind");
            text(provenance.get("sourceReference"), "manifest.publicationProvenance.sourceReference");
            validateCapabilities(manifest.get("requiredSemanticCapabilities"), canonical.policies());

            CompiledSnapshot snapshot = new SnapshotCompiler().compile(new SnapshotIdentity(reference.id(), reference.version()),
                    canonical.datasets(), canonical.policies());
            if (!snapshot.manifest().semanticFingerprint().equals(reference.semanticFingerprint()))
                throw invalid("compiled semantic fingerprint does not match requested reference");
            return new PreparedControlSet(reference, new ReferenceScreeningEngine(snapshot));
        } catch (NodeFailure failure) {
            throw failure;
        } catch (IOException | IllegalArgumentException | ClassCastException exception) {
            throw invalid("Control Set artifact failed canonical validation");
        }
    }

    private static void validateCapabilities(Object raw, List<screeninglab.domain.policy.ScreeningProfile> policies) {
        List<Object> declared = array(raw, "manifest.requiredSemanticCapabilities");
        java.util.TreeSet<String> actual = new java.util.TreeSet<>();
        for (var policy : policies) {
            for (MatchingStrategy strategy : policy.strategies()) actual.add("matching-strategy/" + strategy.name() + "/1");
            actual.add("normalization/" + policy.normalizationMode().name() + "/1");
        }
        java.util.TreeSet<String> found = new java.util.TreeSet<>();
        for (Object value : declared) {
            Map<String, Object> capability = object(value, "semantic capability");
            exactKeys(capability, Set.of("kind", "id", "version"), "semantic capability");
            String entry = text(capability.get("kind"), "capability.kind") + "/"
                    + text(capability.get("id"), "capability.id") + "/" + text(capability.get("version"), "capability.version");
            if (!supported(entry))
                throw new NodeFailure(409, "unsupported_capability", "Control Set requires an unsupported semantic capability");
            if (!found.add(entry)) throw invalid("duplicate semantic capability declaration");
        }
        if (!found.equals(actual)) throw invalid("required semantic capabilities do not match policy payload");
    }

    private static boolean supported(String capability) {
        return capability.equals("matching-strategy/EXACT_NAME/1")
                || capability.equals("normalization/IDENTITY/1")
                || capability.equals("normalization/NFC_LOWER_ROOT/1");
    }

    private static long validatePayload(Object raw, String name, byte[] bytes, String schema) {
        Map<String, Object> info = object(raw, "manifest.payloads." + name);
        exactKeys(info, Set.of("schemaVersion", "sha256", name.equals("datasets.json") ? "datasetCount" : "policyCount"), "payload info");
        if (!schema.equals(text(info.get("schemaVersion"), "payload.schemaVersion")))
            throw invalid(name + " schema does not match manifest");
        if (!sha256(bytes).equals(text(info.get("sha256"), "payload.sha256")))
            throw integrity(name + " SHA-256 does not match manifest");
        long count = integer(info.get(name.equals("datasets.json") ? "datasetCount" : "policyCount"), "payload count");
        if (count < 0)
            throw invalid("negative payload count");
        return count;
    }

    private static String decode(byte[] bytes) throws CharacterCodingException {
        return StandardCharsets.UTF_8.newDecoder().decode(java.nio.ByteBuffer.wrap(bytes)).toString();
    }
    private static String sha256(byte[] bytes) {
        try { return HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(bytes)); }
        catch (NoSuchAlgorithmException exception) { throw new AssertionError(exception); }
    }
    private static Map<String, Object> object(Object value, String path) {
        if (!(value instanceof Map<?, ?> map)) throw new IllegalArgumentException(path + " must be an object");
        @SuppressWarnings("unchecked") Map<String, Object> cast = (Map<String, Object>) map;
        return cast;
    }
    private static List<Object> array(Object value, String path) {
        if (!(value instanceof List<?> list)) throw new IllegalArgumentException(path + " must be an array");
        @SuppressWarnings("unchecked") List<Object> cast = (List<Object>) list;
        return cast;
    }
    private static String text(Object value, String path) {
        if (!(value instanceof String text) || text.isBlank()) throw new IllegalArgumentException(path + " must be non-empty text");
        return text;
    }
    private static long integer(Object value, String path) {
        if (value instanceof Long number) return number;
        if (value instanceof Integer number) return number.longValue();
        throw new IllegalArgumentException(path + " must be an integer JSON number");
    }
    private static void exactKeys(Map<String, Object> map, Set<String> keys, String path) {
        if (!map.keySet().equals(keys)) throw new IllegalArgumentException(path + " has missing or unknown fields");
    }
    private static NodeFailure invalid(String message) { return new NodeFailure(409, "control_set_incompatible", message); }
    private static NodeFailure integrity(String message) { return new NodeFailure(409, "artifact_integrity_mismatch", message); }
}
