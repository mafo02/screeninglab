package screeninglab.lab.fixtures;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.ByteBuffer;
import java.nio.charset.CharacterCodingException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.Instant;
import java.util.ArrayList;
import java.util.HexFormat;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import screeninglab.domain.identity.AttributeProvenance;
import screeninglab.domain.identity.EngineIdentity;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.identity.SubjectId;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.identity.SubjectType;
import screeninglab.domain.input.EvaluationContext;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.input.RequestId;
import screeninglab.domain.input.ScreeningPurpose;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.input.ScreeningSubject;
import screeninglab.domain.input.SourceReference;
import screeninglab.domain.outcome.EvaluationAttribution;
import screeninglab.domain.outcome.ExecutionStatus;
import screeninglab.domain.outcome.MatchingEvidence;
import screeninglab.domain.outcome.OutcomeAttribution;
import screeninglab.domain.outcome.ScreeningDecision;
import screeninglab.domain.outcome.ScreeningFinding;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.domain.outcome.UnavailableAttribution;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.domain.sanctions.Designation;
import screeninglab.domain.sanctions.ListedEntity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.lab.synthetic.population.SyntheticIdentityId;
import screeninglab.lab.workload.RequestTruth;
import screeninglab.lab.workload.SubjectTruth;
import screeninglab.normalization.NormalizationMode;

/** Versioned portable fixture mapping; JSON syntax is handled by Jackson Core. */
public final class PortableFixtureCodec {
    public static final String SCHEMA = "screeninglab-fixture-bundle-v1";
    public static final String DATASET_PAYLOAD_SCHEMA = "screeninglab-fixture-datasets-v1";
    public static final String POLICY_PAYLOAD_SCHEMA = "screeninglab-fixture-policies-v1";
    public static final String CASE_SCHEMA = "screeninglab-fixture-case-v1";
    public static final String DATASETS_FILE = "datasets.json";
    public static final String POLICIES_FILE = "policies.json";
    public static final String CASES_FILE = "cases.jsonl";

    private PortableFixtureCodec() { }

    public static PortableFixtureBundle readBundle(Path directory) throws IOException {
        if (!Files.isDirectory(directory)) throw new IllegalArgumentException("fixture bundle directory does not exist: " + directory);
        Path root = directory.toAbsolutePath().normalize();
        Path manifestPath = root.resolve("manifest.json");
        if (!Files.isRegularFile(manifestPath)) throw new IllegalArgumentException("fixture bundle is missing manifest.json");
        Map<String, Object> manifest = object(FixtureJson.parse(Files.readString(manifestPath, StandardCharsets.UTF_8)),
                "manifest", Set.of("schemaVersion", "producer", "datasetCount", "policyCount", "caseCount",
                        "ordinalRange", "workloadConfigurationFingerprint", "snapshot", "payloadSha256"));
        required(manifest, "manifest", "schemaVersion", "producer", "datasetCount", "policyCount", "caseCount",
                "ordinalRange", "snapshot", "payloadSha256");
        if (!SCHEMA.equals(text(manifest.get("schemaVersion"), "manifest.schemaVersion")))
            throw new IllegalArgumentException("unsupported fixture schema version: " + manifest.get("schemaVersion"));
        Map<String, Object> producer = object(manifest.get("producer"), "manifest.producer",
                Set.of("name", "version", "runtime"));
        required(producer, "manifest.producer", "name", "version", "runtime");
        text(producer.get("name"), "manifest.producer.name");
        text(producer.get("version"), "manifest.producer.version");
        text(producer.get("runtime"), "manifest.producer.runtime");

        Map<String, Object> range = object(manifest.get("ordinalRange"), "manifest.ordinalRange", Set.of("start", "count"));
        required(range, "manifest.ordinalRange", "start", "count");
        long start = integer(range.get("start"), "manifest.ordinalRange.start");
        long caseCount = integer(manifest.get("caseCount"), "manifest.caseCount");
        long rangeCount = integer(range.get("count"), "manifest.ordinalRange.count");
        if (start < 0 || rangeCount <= 0 || rangeCount != caseCount
                || caseCount > screeninglab.lab.session.LaboratoryConfiguration.MAX_WORKLOAD_REQUESTS)
            throw new IllegalArgumentException("manifest ordinal range and case count are invalid");
        try { Math.addExact(start, rangeCount); }
        catch (ArithmeticException exception) { throw new IllegalArgumentException("manifest ordinal range overflows", exception); }

        Map<String, Object> snapshotMap = object(manifest.get("snapshot"), "manifest.snapshot", Set.of("id", "version", "semanticFingerprint"));
        required(snapshotMap, "manifest.snapshot", "id", "version", "semanticFingerprint");
        SnapshotIdentity snapshot = new SnapshotIdentity(text(snapshotMap.get("id"), "manifest.snapshot.id"),
                text(snapshotMap.get("version"), "manifest.snapshot.version"));
        String semanticFingerprint = fingerprint(text(snapshotMap.get("semanticFingerprint"), "manifest.snapshot.semanticFingerprint"));
        String workloadFingerprint = optionalText(manifest, "workloadConfigurationFingerprint", "manifest");
        if (workloadFingerprint != null) fingerprint(workloadFingerprint);

        Map<String, Object> payloadHashes = object(manifest.get("payloadSha256"), "manifest.payloadSha256",
                Set.of(DATASETS_FILE, POLICIES_FILE, CASES_FILE));
        required(payloadHashes, "manifest.payloadSha256", DATASETS_FILE, POLICIES_FILE, CASES_FILE);
        for (String file : List.of(DATASETS_FILE, POLICIES_FILE, CASES_FILE)) {
            String expected = fingerprint(text(payloadHashes.get(file), "manifest.payloadSha256." + file));
            Path payload = root.resolve(file);
            if (!Files.isRegularFile(payload)) throw new IllegalArgumentException("fixture bundle is missing " + file);
            String actual = sha256(payload);
            if (!actual.equals(expected)) throw new IllegalArgumentException(file + " SHA-256 does not match manifest");
        }

        CanonicalPayloads payloads = readCanonicalPayloads(Files.readAllBytes(root.resolve(DATASETS_FILE)),
                Files.readAllBytes(root.resolve(POLICIES_FILE)));
        List<SanctionsDataset> datasets = payloads.datasets();
        if (datasets.size() != int32(manifest.get("datasetCount"), "manifest.datasetCount"))
            throw new IllegalArgumentException("dataset count does not match manifest");
        List<ScreeningProfile> policies = payloads.policies();
        if (policies.size() != int32(manifest.get("policyCount"), "manifest.policyCount"))
            throw new IllegalArgumentException("policy count does not match manifest");
        Set<DatasetIdentity> datasetIds = datasets.stream().map(SanctionsDataset::identity).collect(java.util.stream.Collectors.toSet());
        for (ScreeningProfile policy : policies) for (DatasetIdentity selected : policy.datasets())
            if (!datasetIds.contains(selected)) throw new IllegalArgumentException("policy " + policy.identity()
                    + " references missing dataset " + selected);
        return new PortableFixtureBundle(root, snapshot, semanticFingerprint, workloadFingerprint, start,
                caseCount, datasets, policies, root.resolve(CASES_FILE));
    }

    public static PortableFixtureCase readCase(String line, long expectedOrdinal) throws IOException {
        Map<String, Object> row = object(FixtureJson.parse(line), "case", Set.of("schemaVersion", "ordinal", "request",
                "expectedOutcomeOrigin", "expectedOutcome", "identityTruth"));
        required(row, "case", "schemaVersion", "ordinal", "request", "expectedOutcomeOrigin", "expectedOutcome");
        if (!CASE_SCHEMA.equals(text(row.get("schemaVersion"), "case.schemaVersion")))
            throw new IllegalArgumentException("unsupported fixture case schema");
        long ordinal = integer(row.get("ordinal"), "case.ordinal");
        if (ordinal != expectedOrdinal) throw new IllegalArgumentException("case ordinal " + ordinal + " does not match expected " + expectedOrdinal);
        ScreeningRequest request = readRequest(row.get("request"), "case.request");
        ScreeningOutcome expected = readOutcome(row.get("expectedOutcome"), "case.expectedOutcome");
        RequestTruth truth = row.containsKey("identityTruth") && row.get("identityTruth") != null
                ? readTruth(row.get("identityTruth"), "case.identityTruth") : null;
        return new PortableFixtureCase(ordinal, request, expected,
                text(row.get("expectedOutcomeOrigin"), "case.expectedOutcomeOrigin"), truth);
    }

    /** Parses the canonical M1 dataset and policy payload bytes used by portable Control Sets. */
    public static CanonicalPayloads readCanonicalPayloads(byte[] datasetsBytes, byte[] policiesBytes) throws IOException {
        Map<String, Object> datasetRoot = object(FixtureJson.parse(decodeUtf8(datasetsBytes, DATASETS_FILE)),
                DATASETS_FILE, Set.of("schemaVersion", "datasets"));
        required(datasetRoot, DATASETS_FILE, "schemaVersion", "datasets");
        if (!DATASET_PAYLOAD_SCHEMA.equals(text(datasetRoot.get("schemaVersion"), DATASETS_FILE + ".schemaVersion")))
            throw new IllegalArgumentException("unsupported datasets payload schema");
        List<SanctionsDataset> datasets = readDatasets(array(datasetRoot.get("datasets"), DATASETS_FILE + ".datasets"));

        Map<String, Object> policyRoot = object(FixtureJson.parse(decodeUtf8(policiesBytes, POLICIES_FILE)),
                POLICIES_FILE, Set.of("schemaVersion", "policies"));
        required(policyRoot, POLICIES_FILE, "schemaVersion", "policies");
        if (!POLICY_PAYLOAD_SCHEMA.equals(text(policyRoot.get("schemaVersion"), POLICIES_FILE + ".schemaVersion")))
            throw new IllegalArgumentException("unsupported policies payload schema");
        List<ScreeningProfile> policies = readPolicies(array(policyRoot.get("policies"), POLICIES_FILE + ".policies"));
        Set<DatasetIdentity> datasetIds = datasets.stream().map(SanctionsDataset::identity)
                .collect(java.util.stream.Collectors.toSet());
        for (ScreeningProfile policy : policies) for (DatasetIdentity selected : policy.datasets())
            if (!datasetIds.contains(selected)) throw new IllegalArgumentException("policy " + policy.identity()
                    + " references missing dataset " + selected);
        return new CanonicalPayloads(datasets, policies);
    }

    public static ScreeningRequest readRequestValue(Object value) {
        return readRequest(value, "request");
    }

    public static ScreeningOutcome readOutcomeValue(Object value) {
        return readOutcome(value, "outcome");
    }

    public static Map<String, Object> requestValue(ScreeningRequest value) {
        return request(value);
    }

    public static Map<String, Object> outcomeValue(ScreeningOutcome value) {
        return outcome(value);
    }

    private static String decodeUtf8(byte[] bytes, String path) throws CharacterCodingException {
        return StandardCharsets.UTF_8.newDecoder().decode(ByteBuffer.wrap(bytes)).toString();
    }

    public record CanonicalPayloads(List<SanctionsDataset> datasets, List<ScreeningProfile> policies) {
        public CanonicalPayloads {
            datasets = List.copyOf(datasets);
            policies = List.copyOf(policies);
        }
    }

    public static Map<String, Object> datasetsPayload(List<SanctionsDataset> datasets) {
        return map("schemaVersion", DATASET_PAYLOAD_SCHEMA, "datasets", datasets.stream().map(PortableFixtureCodec::dataset).toList());
    }

    public static Map<String, Object> policiesPayload(List<ScreeningProfile> policies) {
        return map("schemaVersion", POLICY_PAYLOAD_SCHEMA, "policies", policies.stream().map(PortableFixtureCodec::policy).toList());
    }

    public static Map<String, Object> caseRow(long ordinal, ScreeningRequest request, ScreeningOutcome expected,
            RequestTruth truth, String origin) {
        Map<String, Object> row = map("schemaVersion", CASE_SCHEMA, "ordinal", ordinal,
                "request", request(request), "expectedOutcomeOrigin", origin, "expectedOutcome", outcome(expected));
        if (truth != null) row.put("identityTruth", truth(truth));
        return row;
    }

    public static String sha256(Path file) throws IOException {
        try {
            MessageDigest digest = MessageDigest.getInstance("SHA-256");
            try (var input = Files.newInputStream(file)) {
                byte[] buffer = new byte[8192];
                int read;
                while ((read = input.read(buffer)) != -1) digest.update(buffer, 0, read);
            }
            return HexFormat.of().formatHex(digest.digest());
        } catch (NoSuchAlgorithmException exception) {
            throw new IllegalStateException("SHA-256 is required by the Java runtime", exception);
        }
    }

    public static Map<String, Object> map(Object... pairs) {
        Map<String, Object> result = new LinkedHashMap<>();
        for (int i = 0; i < pairs.length; i += 2) result.put((String) pairs[i], pairs[i + 1]);
        return result;
    }

    private static List<SanctionsDataset> readDatasets(List<Object> rows) {
        List<SanctionsDataset> result = new ArrayList<>();
        for (int i = 0; i < rows.size(); i++) {
            String path = DATASETS_FILE + ".datasets[" + i + "]";
            Map<String, Object> row = object(rows.get(i), path, Set.of("identity", "records")); required(row, path, "identity", "records");
            DatasetIdentity identity = readDatasetIdentity(row.get("identity"), path + ".identity");
            List<ListedEntity> records = new ArrayList<>();
            List<Object> entities = array(row.get("records"), path + ".records");
            for (int j = 0; j < entities.size(); j++) {
                String p = path + ".records[" + j + "]";
                Map<String, Object> entity = object(entities.get(j), p, Set.of("sourceIdentity", "names", "designations"));
                required(entity, p, "sourceIdentity", "names", "designations");
                List<IdentityName> names = readNames(array(entity.get("names"), p + ".names"), p + ".names");
                List<Designation> designations = new ArrayList<>();
                List<Object> ds = array(entity.get("designations"), p + ".designations");
                for (int k = 0; k < ds.size(); k++) {
                    Map<String, Object> d = object(ds.get(k), p + ".designations[" + k + "]", Set.of("programme", "value"));
                    required(d, p + ".designations[" + k + "]", "programme", "value");
                    designations.add(new Designation(text(d.get("programme"), p + ".programme"), text(d.get("value"), p + ".value")));
                }
                records.add(new ListedEntity(readSourceIdentity(entity.get("sourceIdentity"), p + ".sourceIdentity"), names, designations));
            }
            result.add(new SanctionsDataset(identity, records));
        }
        return List.copyOf(result);
    }

    private static List<ScreeningProfile> readPolicies(List<Object> rows) {
        List<ScreeningProfile> result = new ArrayList<>();
        for (int i = 0; i < rows.size(); i++) {
            String path = POLICIES_FILE + ".policies[" + i + "]";
            Map<String, Object> row = object(rows.get(i), path, Set.of("identity", "applicableRoles", "requiredRoles", "datasets", "strategies", "normalization"));
            required(row, path, "identity", "applicableRoles", "requiredRoles", "datasets", "strategies", "normalization");
            Map<String, Object> identity = object(row.get("identity"), path + ".identity", Set.of("id", "version"));
            required(identity, path + ".identity", "id", "version");
            PolicyReference reference = new PolicyReference(text(identity.get("id"), path + ".identity.id"), text(identity.get("version"), path + ".identity.version"));
            Set<SubjectRole> applicable = readRoles(array(row.get("applicableRoles"), path + ".applicableRoles"), path + ".applicableRoles");
            Set<SubjectRole> required = readRoles(array(row.get("requiredRoles"), path + ".requiredRoles"), path + ".requiredRoles");
            List<DatasetIdentity> datasets = new ArrayList<>();
            List<Object> refs = array(row.get("datasets"), path + ".datasets");
            for (int j = 0; j < refs.size(); j++) datasets.add(readDatasetIdentity(refs.get(j), path + ".datasets[" + j + "]"));
            Set<MatchingStrategy> strategies = new java.util.LinkedHashSet<>();
            List<Object> strategyRows = array(row.get("strategies"), path + ".strategies");
            for (int j = 0; j < strategyRows.size(); j++) {
                Map<String, Object> strategy = object(strategyRows.get(j), path + ".strategies[" + j + "]", Set.of("id", "version"));
                required(strategy, path + ".strategies[" + j + "]", "id", "version");
                MatchingStrategy parsed = enumValue(MatchingStrategy.class, text(strategy.get("id"), path + ".strategy.id"), path + ".strategy.id");
                if (!parsed.version().equals(text(strategy.get("version"), path + ".strategy.version")))
                    throw new IllegalArgumentException(path + " has unsupported strategy version");
                if (!strategies.add(parsed)) throw new IllegalArgumentException(path + " contains a duplicate strategy");
            }
            Map<String, Object> normalization = object(row.get("normalization"), path + ".normalization", Set.of("id", "version"));
            required(normalization, path + ".normalization", "id", "version");
            NormalizationMode mode = enumValue(NormalizationMode.class,
                    text(normalization.get("id"), path + ".normalization.id"), path + ".normalization.id");
            if (!mode.version().equals(text(normalization.get("version"), path + ".normalization.version")))
                throw new IllegalArgumentException(path + " has unsupported normalization version");
            result.add(new ScreeningProfile(reference, applicable, required, datasets, strategies, mode));
        }
        return List.copyOf(result);
    }

    private static List<IdentityName> readNames(List<Object> values, String path) {
        List<IdentityName> result = new ArrayList<>();
        for (int i = 0; i < values.size(); i++) {
            Map<String, Object> row = object(values.get(i), path + "[" + i + "]", Set.of("value", "provenance"));
            required(row, path + "[" + i + "]", "value", "provenance");
            Map<String, Object> provenance = object(row.get("provenance"), path + "[" + i + "].provenance",
                    Set.of("source", "recordReference", "attributeReference"));
            required(provenance, path + ".provenance", "source", "recordReference", "attributeReference");
            result.add(new IdentityName(text(row.get("value"), path + ".value"), new AttributeProvenance(
                    text(provenance.get("source"), path + ".provenance.source"),
                    text(provenance.get("recordReference"), path + ".provenance.recordReference"),
                    text(provenance.get("attributeReference"), path + ".provenance.attributeReference"))));
        }
        return List.copyOf(result);
    }

    private static ScreeningRequest readRequest(Object value, String path) {
        Map<String, Object> row = object(value, path, Set.of("id", "sourceReference", "context", "purpose", "policy", "subjects"));
        required(row, path, "id", "sourceReference", "context", "purpose", "policy", "subjects");
        Map<String, Object> context = object(row.get("context"), path + ".context", Set.of("evaluatedAt"));
        required(context, path + ".context", "evaluatedAt");
        Map<String, Object> policy = object(row.get("policy"), path + ".policy", Set.of("id", "version"));
        required(policy, path + ".policy", "id", "version");
        List<ScreeningSubject> subjects = new ArrayList<>();
        List<Object> subjectRows = array(row.get("subjects"), path + ".subjects");
        for (int i = 0; i < subjectRows.size(); i++) {
            String p = path + ".subjects[" + i + "]";
            Map<String, Object> s = object(subjectRows.get(i), p, Set.of("id", "type", "role", "names"));
            required(s, p, "id", "type", "role", "names");
            subjects.add(new ScreeningSubject(new SubjectId(text(s.get("id"), p + ".id")),
                    enumValue(SubjectType.class, text(s.get("type"), p + ".type"), p + ".type"),
                    new SubjectRole(text(s.get("role"), p + ".role")), readNames(array(s.get("names"), p + ".names"), p + ".names")));
        }
        return new ScreeningRequest(new RequestId(text(row.get("id"), path + ".id")),
                new SourceReference(text(row.get("sourceReference"), path + ".sourceReference")),
                new EvaluationContext(instant(text(context.get("evaluatedAt"), path + ".context.evaluatedAt"), path + ".context.evaluatedAt")),
                enumValue(ScreeningPurpose.class, text(row.get("purpose"), path + ".purpose"), path + ".purpose"),
                new PolicyReference(text(policy.get("id"), path + ".policy.id"), text(policy.get("version"), path + ".policy.version")), subjects);
    }

    private static ScreeningOutcome readOutcome(Object value, String path) {
        Map<String, Object> row = object(value, path, Set.of("status", "decision", "attribution", "findings"));
        required(row, path, "status", "decision", "attribution", "findings");
        ExecutionStatus status = enumValue(ExecutionStatus.class, text(row.get("status"), path + ".status"), path + ".status");
        ScreeningDecision decision = enumValue(ScreeningDecision.class, text(row.get("decision"), path + ".decision"), path + ".decision");
        Map<String, Object> attribution = object(row.get("attribution"), path + ".attribution",
                Set.of("kind", "requestId", "evaluatedAt", "policy", "snapshot", "engine", "reason"));
        required(attribution, path + ".attribution", "kind");
        String kind = text(attribution.get("kind"), path + ".attribution.kind");
        OutcomeAttribution typed;
        if (kind.equals("evaluation")) {
            required(attribution, path + ".attribution", "requestId", "evaluatedAt", "policy", "snapshot");
            Map<String, Object> policy = object(attribution.get("policy"), path + ".attribution.policy", Set.of("id", "version"));
            required(policy, path + ".attribution.policy", "id", "version");
            Map<String, Object> snapshot = object(attribution.get("snapshot"), path + ".attribution.snapshot", Set.of("id", "version"));
            required(snapshot, path + ".attribution.snapshot", "id", "version");
            Map<String, Object> engine = attribution.containsKey("engine") && attribution.get("engine") != null
                    ? object(attribution.get("engine"), path + ".attribution.engine", Set.of("name", "version")) : map("name", "fixture-expected", "version", "1");
            required(engine, path + ".attribution.engine", "name", "version");
            typed = new EvaluationAttribution(new RequestId(text(attribution.get("requestId"), path + ".attribution.requestId")),
                    new EvaluationContext(instant(text(attribution.get("evaluatedAt"), path + ".attribution.evaluatedAt"), path + ".attribution.evaluatedAt")),
                    new PolicyReference(text(policy.get("id"), path + ".attribution.policy.id"), text(policy.get("version"), path + ".attribution.policy.version")),
                    new SnapshotIdentity(text(snapshot.get("id"), path + ".attribution.snapshot.id"), text(snapshot.get("version"), path + ".attribution.snapshot.version")),
                    new EngineIdentity(text(engine.get("name"), path + ".attribution.engine.name"), text(engine.get("version"), path + ".attribution.engine.version")));
        } else if (kind.equals("unavailable")) {
            String reason = optionalText(attribution, "reason", path + ".attribution");
            typed = new UnavailableAttribution(reason == null ? "fixture expected unavailable attribution" : reason);
        } else throw new IllegalArgumentException(path + ".attribution.kind is unsupported: " + kind);
        List<ScreeningFinding> findings = new ArrayList<>();
        List<Object> findingRows = array(row.get("findings"), path + ".findings");
        for (int i = 0; i < findingRows.size(); i++) {
            String p = path + ".findings[" + i + "]";
            Map<String, Object> f = object(findingRows.get(i), p, Set.of("subjectId", "sourceIdentity", "evidence"));
            required(f, p, "subjectId", "sourceIdentity", "evidence");
            List<MatchingEvidence> evidence = new ArrayList<>();
            List<Object> rows = array(f.get("evidence"), p + ".evidence");
            for (int j = 0; j < rows.size(); j++) {
                String ep = p + ".evidence[" + j + "]";
                Map<String, Object> e = object(rows.get(j), ep, Set.of("subjectName", "listedName", "strategy"));
                required(e, ep, "subjectName", "listedName", "strategy");
                Map<String, Object> strategy = object(e.get("strategy"), ep + ".strategy", Set.of("id", "version"));
                required(strategy, ep + ".strategy", "id", "version");
                MatchingStrategy parsed = enumValue(MatchingStrategy.class, text(strategy.get("id"), ep + ".strategy.id"), ep + ".strategy.id");
                if (!parsed.version().equals(text(strategy.get("version"), ep + ".strategy.version")))
                    throw new IllegalArgumentException(ep + ".strategy has unsupported version");
                evidence.add(new MatchingEvidence(readSingleName(e.get("subjectName"), ep + ".subjectName"),
                        readSingleName(e.get("listedName"), ep + ".listedName"), parsed));
            }
            findings.add(new ScreeningFinding(new SubjectId(text(f.get("subjectId"), p + ".subjectId")),
                    readSourceIdentity(f.get("sourceIdentity"), p + ".sourceIdentity"), evidence));
        }
        return new ScreeningOutcome(status, decision, typed, findings);
    }

    private static IdentityName readSingleName(Object value, String path) {
        List<IdentityName> names = readNames(List.of(value), path);
        return names.getFirst();
    }

    private static RequestTruth readTruth(Object value, String path) {
        Map<String, Object> row = object(value, path, Set.of("requestId", "dataset", "datasetContentFingerprint", "subjects"));
        required(row, path, "requestId", "dataset", "datasetContentFingerprint", "subjects");
        DatasetIdentity dataset = readDatasetIdentity(row.get("dataset"), path + ".dataset");
        List<SubjectTruth> subjects = new ArrayList<>();
        List<Object> values = array(row.get("subjects"), path + ".subjects");
        for (int i = 0; i < values.size(); i++) {
            String p = path + ".subjects[" + i + "]";
            Map<String, Object> subject = object(values.get(i), p, Set.of("subjectId", "syntheticIdentity", "sourceIdentities"));
            required(subject, p, "subjectId", "syntheticIdentity", "sourceIdentities");
            Map<String, Object> synthetic = object(subject.get("syntheticIdentity"), p + ".syntheticIdentity", Set.of("populationId", "ordinal"));
            required(synthetic, p + ".syntheticIdentity", "populationId", "ordinal");
            long ordinal;
            try { ordinal = Long.parseLong(text(synthetic.get("ordinal"), p + ".syntheticIdentity.ordinal")); }
            catch (NumberFormatException exception) { throw new IllegalArgumentException(p + ".syntheticIdentity.ordinal must be a nonnegative signed 64-bit decimal string", exception); }
            List<SourceIdentity> sources = new ArrayList<>();
            List<Object> sourceRows = array(subject.get("sourceIdentities"), p + ".sourceIdentities");
            for (int j = 0; j < sourceRows.size(); j++) sources.add(readSourceIdentity(sourceRows.get(j), p + ".sourceIdentities[" + j + "]"));
            subjects.add(new SubjectTruth(new SubjectId(text(subject.get("subjectId"), p + ".subjectId")),
                    new SyntheticIdentityId(text(synthetic.get("populationId"), p + ".syntheticIdentity.populationId"), ordinal), sources));
        }
        return new RequestTruth(new RequestId(text(row.get("requestId"), path + ".requestId")), dataset,
                fingerprint(text(row.get("datasetContentFingerprint"), path + ".datasetContentFingerprint")), subjects);
    }

    private static Map<String, Object> dataset(SanctionsDataset value) {
        return map("identity", datasetIdentity(value.identity()), "records", value.entities().stream().map(entity -> map(
                "sourceIdentity", sourceIdentity(entity.identity()), "names", names(entity.names()),
                "designations", entity.designations().stream().map(d -> map("programme", d.programme(), "value", d.value())).toList())).toList());
    }

    private static Map<String, Object> policy(ScreeningProfile value) {
        return map("identity", policyReference(value.identity()),
                "applicableRoles", value.applicableRoles().stream().map(SubjectRole::value).toList(),
                "requiredRoles", value.requiredRoles().stream().map(SubjectRole::value).toList(),
                "datasets", value.datasets().stream().map(PortableFixtureCodec::datasetIdentity).toList(),
                "strategies", value.strategies().stream().map(s -> map("id", s.name(), "version", s.version())).toList(),
                "normalization", map("id", value.normalizationMode().name(), "version", value.normalizationMode().version()));
    }

    private static Map<String, Object> request(ScreeningRequest value) {
        return map("id", value.id().value(), "sourceReference", value.sourceReference().value(),
                "context", map("evaluatedAt", value.context().evaluatedAt().toString()), "purpose", value.purpose().name(),
                "policy", policyReference(value.policy()), "subjects", value.subjects().stream().map(subject -> map(
                        "id", subject.id().value(), "type", subject.type().name(), "role", subject.role().value(),
                        "names", names(subject.names()))).toList());
    }

    private static Map<String, Object> outcome(ScreeningOutcome value) {
        Map<String, Object> attribution;
        if (value.attribution() instanceof EvaluationAttribution a) attribution = map("kind", "evaluation",
                "requestId", a.requestId().value(), "evaluatedAt", a.context().evaluatedAt().toString(),
                "policy", policyReference(a.policy()), "snapshot", snapshotIdentity(a.snapshot()),
                "engine", map("name", a.engine().name(), "version", a.engine().version()));
        else attribution = map("kind", "unavailable", "reason", ((UnavailableAttribution) value.attribution()).reason());
        return map("status", value.status().name(), "decision", value.decision().name(), "attribution", attribution,
                "findings", value.findings().stream().map(f -> map("subjectId", f.subjectId().value(),
                        "sourceIdentity", sourceIdentity(f.listedEntity()), "evidence", f.evidence().stream().map(e -> map(
                                "subjectName", name(e.subjectName()), "listedName", name(e.listedName()),
                                "strategy", map("id", e.strategy().name(), "version", e.strategy().version()))).toList())).toList());
    }

    private static Map<String, Object> truth(RequestTruth value) {
        return map("requestId", value.requestId().value(), "dataset", datasetIdentity(value.datasetIdentity()),
                "datasetContentFingerprint", value.datasetContentFingerprint(), "subjects", value.subjects().stream().map(s -> map(
                        "subjectId", s.subjectId().value(), "syntheticIdentity", map("populationId", s.syntheticIdentityId().populationId(),
                                "ordinal", Long.toString(s.syntheticIdentityId().ordinal())),
                        "sourceIdentities", s.sourceIdentities().stream().map(PortableFixtureCodec::sourceIdentity).toList())).toList());
    }

    private static List<Map<String, Object>> names(List<IdentityName> values) { return values.stream().map(PortableFixtureCodec::name).toList(); }
    private static Map<String, Object> name(IdentityName value) { return map("value", value.value(), "provenance", map(
            "source", value.provenance().source(), "recordReference", value.provenance().recordReference(),
            "attributeReference", value.provenance().attributeReference())); }
    private static Map<String, Object> policyReference(PolicyReference value) { return map("id", value.policyId(), "version", value.version()); }
    private static Map<String, Object> snapshotIdentity(SnapshotIdentity value) { return map("id", value.snapshotId(), "version", value.version()); }
    private static Map<String, Object> datasetIdentity(DatasetIdentity value) { return map("id", value.datasetId(), "version", value.version()); }
    private static Map<String, Object> sourceIdentity(SourceIdentity value) { return map(
            "authority", value.authority(), "source", value.source(), "recordId", value.recordId()); }

    private static DatasetIdentity readDatasetIdentity(Object value, String path) {
        Map<String, Object> row = object(value, path, Set.of("id", "version")); required(row, path, "id", "version");
        return new DatasetIdentity(text(row.get("id"), path + ".id"), text(row.get("version"), path + ".version"));
    }

    private static SourceIdentity readSourceIdentity(Object value, String path) {
        Map<String, Object> row = object(value, path, Set.of("authority", "source", "recordId"));
        required(row, path, "authority", "source", "recordId");
        return new SourceIdentity(text(row.get("authority"), path + ".authority"),
                text(row.get("source"), path + ".source"), text(row.get("recordId"), path + ".recordId"));
    }

    private static Set<SubjectRole> readRoles(List<Object> values, String path) {
        java.util.LinkedHashSet<SubjectRole> roles = new java.util.LinkedHashSet<>();
        for (int i = 0; i < values.size(); i++) {
            if (!roles.add(new SubjectRole(text(values.get(i), path + "[" + i + "]"))))
                throw new IllegalArgumentException(path + " contains a duplicate role");
        }
        return Set.copyOf(roles);
    }

    private static String fingerprint(String value) {
        if (!value.matches("[0-9a-f]{64}")) throw new IllegalArgumentException("fingerprint must be 64 lowercase hexadecimal characters");
        return value;
    }

    private static Instant instant(String value, String path) {
        if (!value.matches("[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\\.[0-9]{1,9})?Z"))
            throw new IllegalArgumentException(path + " must use the shared UTC instant representation");
        try {
            return java.time.LocalDateTime.parse(value.substring(0, value.length() - 1),
                    java.time.format.DateTimeFormatter.ISO_LOCAL_DATE_TIME).toInstant(java.time.ZoneOffset.UTC);
        }
        catch (java.time.format.DateTimeParseException exception) {
            throw new IllegalArgumentException(path + " must be a valid UTC calendar/time value", exception);
        }
    }

    private static <E extends Enum<E>> E enumValue(Class<E> type, String value, String path) {
        try { return Enum.valueOf(type, value); }
        catch (IllegalArgumentException exception) { throw new IllegalArgumentException(path + " has unsupported token " + value, exception); }
    }

    private static Map<String, Object> object(Object value, String path, Set<String> fields) {
        return FixtureJson.object(value, path, fields.toArray(String[]::new));
    }
    private static void required(Map<String, Object> value, String path, String... fields) { FixtureJson.required(value, path, fields); }
    private static String text(Object value, String path) { return FixtureJson.text(value, path); }
    private static String optionalText(Map<String, Object> value, String key, String path) { return FixtureJson.optionalText(value, key, path); }
    private static long integer(Object value, String path) { return FixtureJson.integer(value, path); }
    private static int int32(Object value, String path) { return FixtureJson.int32(value, path); }
    private static List<Object> array(Object value, String path) { return FixtureJson.array(value, path); }
}
