package screeninglab.lab.benchmark;

import java.io.BufferedOutputStream;
import java.io.IOException;
import java.math.BigDecimal;
import java.math.MathContext;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.time.Instant;
import java.util.ArrayList;
import java.util.EnumMap;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.zip.ZipEntry;
import java.util.zip.ZipOutputStream;
import screeninglab.control.compilation.SnapshotCompiler;
import screeninglab.domain.identity.AttributeProvenance;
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
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.domain.sanctions.DatasetIdentity;
import screeninglab.domain.sanctions.Designation;
import screeninglab.domain.sanctions.ListedEntity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.domain.snapshot.SnapshotIdentity;
import screeninglab.fingerprint.CanonicalSanctionsFingerprint;
import screeninglab.lab.fixtures.FixtureJson;
import screeninglab.lab.fixtures.PortableFixtureBundle;
import screeninglab.lab.fixtures.PortableFixtureCase;
import screeninglab.lab.fixtures.PortableFixtureCodec;
import screeninglab.lab.fixtures.PortableFixtureExporter;
import screeninglab.lab.fixtures.PortableFixtureVerifier;
import screeninglab.lab.session.LaboratoryConfiguration;
import screeninglab.lab.session.LaboratorySession;
import screeninglab.lab.synthetic.population.NameVocabulary;
import screeninglab.lab.synthetic.population.PopulationConfiguration;
import screeninglab.lab.synthetic.population.SyntheticIdentityId;
import screeninglab.lab.synthetic.sanctions.SyntheticDatasetConfiguration;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsDataset;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsGenerator;
import screeninglab.lab.workload.GeneratedRequest;
import screeninglab.lab.workload.RequestProfile;
import screeninglab.lab.workload.RequestTruth;
import screeninglab.lab.workload.Scenario;
import screeninglab.lab.workload.SubjectTruth;
import screeninglab.lab.workload.SyntheticWorkload;
import screeninglab.lab.workload.SyntheticWorkloadConfiguration;
import screeninglab.normalization.NormalizationMode;
import screeninglab.prepared.CompiledSnapshot;

/** Materializes published v2 fixtures from the versioned M1.6 definitions. */
public final class BenchmarkCorpusMaterializer {
    public record PublishedCorpus(List<Path> suites, Map<String, String> suiteHashes, Path archive,
            String archiveSha256, List<String> workloadSummaries) { }

    public PublishedCorpus materialize(Path repository, Path fixtureRoot, Path suiteOutput, Path archive)
            throws IOException {
        return materialize(repository, fixtureRoot, suiteOutput, archive,
                List.of("smoke-v1.json", "reference-v1.json"));
    }

    public PublishedCorpus materialize(Path repository, Path fixtureRoot, Path suiteOutput, Path archive,
            List<String> suiteFiles) throws IOException {
        Path repo = repository.toAbsolutePath().normalize();
        Path fixtures = fixtureRoot.toAbsolutePath().normalize();
        Path suiteDirectory = suiteOutput.toAbsolutePath().normalize();
        Path archivePath = archive.toAbsolutePath().normalize();
        if (Files.exists(archivePath)) throw new IllegalArgumentException("corpus archive already exists: " + archivePath);
        Files.createDirectories(fixtures);
        Files.createDirectories(suiteDirectory);
        List<Path> publishedSuites = new ArrayList<>();
        Map<String, String> suiteHashes = new LinkedHashMap<>();
        List<String> summaries = new ArrayList<>();
        for (String file : suiteFiles) {
            if (!List.of("smoke-v1.json", "reference-v1.json").contains(file))
                throw new IllegalArgumentException("unsupported benchmark suite file: " + file);
            Path sourceSuite = repo.resolve("benchmarks/suites").resolve(file);
            Map<String, Object> suite = object(parse(sourceSuite), sourceSuite.toString());
            String suiteStatus = string(suite.get("status"), "status");
            String suiteVersion = string(suite.get("suite_version"), "suite_version");
            if (!(suiteStatus.equals("draft") && suiteVersion.equals("1"))
                    && !(suiteStatus.equals("published") && suiteVersion.equals("2")))
                throw new IllegalArgumentException("only M1.6 draft v1 or published v2 suites may be materialized: " + sourceSuite);
            List<Object> workloads = array(suite.get("workloads"), "workloads");
            for (Object rawWorkload : workloads) {
                Map<String, Object> workload = object(rawWorkload, "workload");
                String workloadId = string(workload.get("workload_id"), "workload_id");
                String fixtureRelative = string(object(workload.get("fixture"), "fixture").get("locator") instanceof Map<?, ?>
                        ? object(object(workload.get("fixture"), "fixture").get("locator"), "locator").get("path") : null,
                        "fixture.locator.path");
                Path fixtureDestination = resolveWithin(fixtures, fixtureRelative);
                if (Files.exists(fixtureDestination))
                    throw new IllegalArgumentException("refusing to overwrite existing fixture bundle: " + fixtureDestination);
                Map<String, Object> definition = object(workload.get("definition"), "definition");
                Map<String, Object> requestDefinition = object(definition.get("request"), "definition.request");
                Map<String, Object> fixture = object(workload.get("fixture"), "fixture");
                String originKind = string(object(workload.get("origin"), "origin").get("kind"), "origin.kind");
                WorkloadMaterial material = originKind.equals("synthetic")
                        ? syntheticMaterial(workloadId, definition, object(workload.get("origin"), "origin"), requestDefinition, fixture)
                        : handcraftedMaterial(workloadId, definition, object(workload.get("origin"), "origin"), requestDefinition, fixture);
                Files.createDirectories(fixtureDestination.getParent());
                long caseCount = number(object(workload.get("case_range"), "case_range").get("count"), "case_range.count");
                long start = number(object(workload.get("case_range"), "case_range").get("start"), "case_range.start");
                List<String> findingsByCase = new ArrayList<>(Math.toIntExact(caseCount));
                List<Integer> findingCounts = new ArrayList<>(Math.toIntExact(caseCount));
                List<Integer> evidenceCounts = new ArrayList<>(Math.toIntExact(caseCount));
                new PortableFixtureExporter().exportCases(fixtureDestination, material.snapshot(), start, caseCount,
                        material.workloadFingerprint(), ordinal -> {
                            PortableFixtureCase row = material.caseAt().apply(ordinal);
                            if (workloadId.equals("REF-06")) {
                                int evidence = row.expectedOutcome().findings().stream().mapToInt(f -> f.evidence().size()).sum();
                                SubjectId target = row.request().subjects().getFirst().id();
                                if (row.expectedOutcome().findings().size() != 2 || evidence != 4
                                        || row.expectedOutcome().findings().stream().anyMatch(f -> !f.subjectId().equals(target)))
                                    throw new IllegalArgumentException("REF-06 collision target must have exactly two findings and four evidence occurrences");
                            }
                            findingsByCase.add(row.expectedOutcome().findings().isEmpty() ? "negative" : "finding");
                            findingCounts.add(row.expectedOutcome().findings().size());
                            evidenceCounts.add(row.expectedOutcome().findings().stream().mapToInt(f -> f.evidence().size()).sum());
                            return row;
                        });
                PortableFixtureBundle bundle = PortableFixtureCodec.readBundle(fixtureDestination);
                if (!bundle.snapshot().equals(material.snapshot().manifest().identity())
                        || !bundle.semanticFingerprint().equals(material.snapshot().manifest().semanticFingerprint())
                        || bundle.startOrdinal() != start || bundle.caseCount() != caseCount)
                    throw new IllegalStateException("published fixture manifest does not match materialization inputs: " + workloadId);
                validateWorkloadResults(workloadId, definition, requestDefinition, material, findingsByCase,
                        findingCounts, evidenceCounts);
                var verification = new PortableFixtureVerifier().verify(fixtureDestination);
                if (!verification.successful() || verification.casesVerified() != caseCount)
                    throw new IllegalStateException("independent fixture conformance failed for " + workloadId
                            + ": checked=" + verification.casesVerified() + ", mismatches=" + verification.mismatchCount()
                            + ", examples=" + verification.mismatchExamples());

                fixture.put("state", "resolved");
                fixture.put("manifest_sha256", PortableFixtureCodec.sha256(fixtureDestination.resolve("manifest.json")));
                Map<String, Object> payloadHashes = object(fixture.get("payload_sha256"), "fixture.payload_sha256");
                for (String payload : List.of("datasets.json", "policies.json", "cases.jsonl"))
                    payloadHashes.put(payload, PortableFixtureCodec.sha256(fixtureDestination.resolve(payload)));
                Map<String, Object> snapshot = object(fixture.get("snapshot"), "fixture.snapshot");
                snapshot.put("id", bundle.snapshot().snapshotId());
                snapshot.put("version", bundle.snapshot().version());
                snapshot.put("semantic_fingerprint", bundle.semanticFingerprint());
                long findingCount = findingsByCase.stream().filter("finding"::equals).count();
                String summary = workloadId + ": cases=" + caseCount + ", conformance=" + verification.casesVerified()
                        + ", findings=" + findingCount;
                if (workloadId.equals("REF-04"))
                    summary += ", finding_rate=" + BigDecimal.valueOf(findingCount)
                            .divide(BigDecimal.valueOf(caseCount), MathContext.DECIMAL64).toPlainString();
                summaries.add(summary);
            }
            suite.put("suite_version", "2");
            suite.put("status", "published");
            if (file.equals("reference-v1.json"))
                suite.put("description", "Published finite sequential workloads with materialized, independently validated fixture bundles.");
            Path stagedSuite = suiteDirectory.resolve(file + ".tmp");
            Files.writeString(stagedSuite, FixtureJson.writePretty(suite) + "\n", StandardCharsets.UTF_8);
            Path publishedSuite = suiteDirectory.resolve(file);
            Files.move(stagedSuite, publishedSuite, StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE);
            publishedSuites.add(publishedSuite);
            suiteHashes.put(file, PortableFixtureCodec.sha256(publishedSuite));
        }
        writeArchive(repo, fixtures, publishedSuites, archivePath);
        return new PublishedCorpus(List.copyOf(publishedSuites), Map.copyOf(suiteHashes), archivePath,
                PortableFixtureCodec.sha256(archivePath), List.copyOf(summaries));
    }

    private static WorkloadMaterial syntheticMaterial(String workloadId, Map<String, Object> definition,
            Map<String, Object> origin, Map<String, Object> requestDefinition, Map<String, Object> fixture) {
        Map<String, Object> datasetValues = object(definition.get("dataset"), "dataset");
        Map<String, Object> requestValues = requestDefinition;
        Map<String, Object> populationValues = object(origin.get("population"), "origin.population");
        PopulationConfiguration population = new PopulationConfiguration(workloadId.toLowerCase() + "-population",
                integer(populationValues.get("people"), "population.people"),
                integer(populationValues.get("organisations"), "population.organisations"),
                integer(populationValues.get("aliases_per_identity"), "population.aliases_per_identity"),
                number(populationValues.get("seed"), "population.seed"),
                string(populationValues.get("generator_version"), "population.generator_version"));
        DatasetIdentity datasetIdentity = new DatasetIdentity(string(datasetValues.get("dataset_id"), "dataset_id"),
                string(datasetValues.get("dataset_version"), "dataset_version"));
        SyntheticDatasetConfiguration datasetConfiguration = new SyntheticDatasetConfiguration(datasetIdentity,
                string(datasetValues.get("authority"), "authority"), string(datasetValues.get("source_a"), "source_a"),
                string(datasetValues.get("source_b"), "source_b"), integer(datasetValues.get("source_a_records"), "source_a_records"),
                integer(datasetValues.get("source_b_records"), "source_b_records"), integer(datasetValues.get("aliases_per_record"), "aliases_per_record"),
                integer(datasetValues.get("overlap_identities"), "overlap_identities"),
                number(origin.get("dataset_seed"), "dataset_seed"), string(origin.get("dataset_generator_version"), "dataset_generator_version"));
        SyntheticWorkloadConfiguration workloadConfiguration = workloadConfiguration(requestValues);
        List<ScreeningProfile> policies = List.of(policy(requestValues, datasetIdentity));
        LaboratoryConfiguration configuration = new LaboratoryConfiguration(
                string(origin.get("vocabulary_version"), "vocabulary_version"), population, datasetConfiguration,
                workloadConfiguration, string(object(fixture.get("snapshot"), "fixture.snapshot").get("id"), "snapshot.id"), policies);
        LaboratorySession session = new LaboratorySession(configuration);
        SyntheticSanctionsDataset dataset = session.generateDataset();
        CompiledSnapshot snapshot = session.compileSnapshot();
        SyntheticWorkload workload = session.prepareWorkload();
        validateSyntheticShape(dataset, workload, datasetValues, requestValues, populationValues);
        ExpectedOutcomeOracle oracle = new ExpectedOutcomeOracle(List.of(dataset.canonicalDataset()), policies,
                snapshot.manifest().identity());
        return new WorkloadMaterial(snapshot, workload.configurationFingerprint(), ordinal -> {
            GeneratedRequest generated = workload.requestAt(ordinal);
            return new PortableFixtureCase(ordinal, generated.request(), oracle.evaluate(generated.request()),
                    "reference-generated", generated.truth());
        }, dataset, null);
    }

    private static void validateSyntheticShape(SyntheticSanctionsDataset dataset, SyntheticWorkload workload,
            Map<String, Object> datasetValues, Map<String, Object> requestValues, Map<String, Object> populationValues) {
        if (dataset.sourceRecordCount() != integer(datasetValues.get("source_record_count"), "source_record_count")
                || dataset.configuration().sourceARecordCount() != integer(datasetValues.get("source_a_records"), "source_a_records")
                || dataset.configuration().sourceBRecordCount() != integer(datasetValues.get("source_b_records"), "source_b_records")
                || dataset.configuration().aliasesPerRecord() != integer(datasetValues.get("aliases_per_record"), "aliases_per_record")
                || dataset.configuration().overlapCount() != integer(datasetValues.get("overlap_identities"), "overlap_identities")
                || dataset.distinctIdentityCount() != integer(datasetValues.get("distinct_identities"), "distinct_identities")
                || dataset.searchableNameEntryCount() != Math.multiplyExact(dataset.sourceRecordCount(),
                        integer(datasetValues.get("name_occurrences_per_record"), "name_occurrences_per_record")))
            throw new IllegalArgumentException("synthetic dataset counts disagree with suite definition");
        if (dataset.crossSourceIdentityIds().size() != integer(datasetValues.get("overlap_identities"), "overlap_identities"))
            throw new IllegalArgumentException("synthetic overlap count disagrees with suite definition");
        Map<Scenario, Integer> configured = workload.configuration().scenarioCounts();
        EnumMap<Scenario, Integer> observed = new EnumMap<>(Scenario.class);
        for (Scenario scenario : Scenario.values()) observed.put(scenario, 0);
        for (long ordinal = 0; ordinal < workload.size(); ordinal++) {
            GeneratedRequest generated = workload.requestAt(ordinal);
            observed.merge(generated.scenario(), 1, Math::addExact);
            if (generated.request().subjects().size() != integer(requestValues.get("subjects_per_request"), "subjects_per_request"))
                throw new IllegalArgumentException("generated subject count disagrees with suite definition");
            List<Object> roleOrder = array(requestValues.get("applicable_roles_in_profile_order"), "applicable roles");
            for (int position = 0; position < generated.request().subjects().size(); position++) {
                if (!generated.request().subjects().get(position).role().value().equals(string(roleOrder.get(position), "role")))
                    throw new IllegalArgumentException("generated role order disagrees with suite definition");
            }
            if (generated.request().subjects().stream().anyMatch(s -> s.names().size() != integer(requestValues.get("request_names_per_subject"), "request_names_per_subject")))
                throw new IllegalArgumentException("generated request-name count disagrees with suite definition");
        }
        if (!configured.equals(observed)) throw new IllegalArgumentException("generated scenario distribution disagrees with suite definition");
        if (dataset.configuration().recordCount() != dataset.sourceRecordCount())
            throw new IllegalArgumentException("generator source-record count is inconsistent");
        if (integer(populationValues.get("aliases_per_identity"), "population.aliases_per_identity")
                < dataset.configuration().aliasesPerRecord()) throw new IllegalArgumentException("population alias supply is too small");
    }

    private static SyntheticWorkloadConfiguration workloadConfiguration(Map<String, Object> values) {
        EnumMap<Scenario, Integer> scenarios = new EnumMap<>(Scenario.class);
        for (Object raw : array(values.get("scenario_composition"), "scenario_composition")) {
            Map<String, Object> item = object(raw, "scenario");
            Scenario scenario = Scenario.valueOf(string(item.get("scenario"), "scenario"));
            scenarios.put(scenario, integer(item.get("requests"), "requests"));
        }
        Map<String, Object> normalization = object(values.get("normalization"), "normalization");
        NormalizationMode mode = NormalizationMode.valueOf(string(normalization.get("id"), "normalization.id"));
        if (!mode.version().equals(string(normalization.get("version"), "normalization.version")))
            throw new IllegalArgumentException("unsupported normalization version");
        return new SyntheticWorkloadConfiguration(string(values.get("workload_id"), "workload_id"),
                integer(values.get("request_count"), "request_count"), 31L, SyntheticWorkload.GENERATOR_VERSION,
                RequestProfile.valueOf(string(values.get("subject_profile"), "subject_profile")),
                new PolicyReference(string(object(values.get("policy"), "policy").get("id"), "policy.id"),
                        string(object(values.get("policy"), "policy").get("version"), "policy.version")),
                ScreeningPurpose.valueOf(string(values.get("purpose"), "purpose")),
                Instant.parse(string(values.get("first_evaluation_time"), "first_evaluation_time")),
                number(values.get("evaluation_interval_ms"), "evaluation_interval_ms"), scenarios);
    }

    private static ScreeningProfile policy(Map<String, Object> request, DatasetIdentity dataset) {
        Map<String, Object> p = object(request.get("policy"), "policy");
        Set<SubjectRole> applicable = new java.util.LinkedHashSet<>();
        for (Object role : array(request.get("applicable_roles_in_profile_order"), "applicable roles"))
            applicable.add(new SubjectRole(string(role, "role")));
        Set<SubjectRole> required = new java.util.LinkedHashSet<>();
        for (Object role : array(request.get("required_roles"), "required roles")) required.add(new SubjectRole(string(role, "role")));
        Map<String, Object> normalization = object(request.get("normalization"), "normalization");
        NormalizationMode mode = NormalizationMode.valueOf(string(normalization.get("id"), "normalization.id"));
        if (!mode.version().equals(string(normalization.get("version"), "normalization.version")))
            throw new IllegalArgumentException("unsupported normalization version");
        return new ScreeningProfile(new PolicyReference(string(p.get("id"), "policy.id"), string(p.get("version"), "policy.version")),
                applicable, required, List.of(dataset), Set.of(MatchingStrategy.EXACT_NAME), mode);
    }

    private static WorkloadMaterial handcraftedMaterial(String workloadId, Map<String, Object> definition,
            Map<String, Object> origin, Map<String, Object> requestDefinition, Map<String, Object> fixture) {
        Map<String, Object> datasetValues = object(definition.get("dataset"), "dataset");
        DatasetIdentity datasetIdentity = new DatasetIdentity(string(datasetValues.get("dataset_id"), "dataset_id"),
                string(datasetValues.get("dataset_version"), "dataset_version"));
        List<ListedEntity> records = new ArrayList<>();
        Map<Long, List<SourceIdentity>> truthSources = new HashMap<>();
        int sourceA = integer(datasetValues.get("source_a_records"), "source_a_records");
        int sourceB = integer(datasetValues.get("source_b_records"), "source_b_records");
        int rows = Math.addExact(sourceA, sourceB);
        String recipe = string(origin.get("recipe_id"), "recipe_id");
        for (int index = 0; index < rows; index++) {
            String source = index < sourceA ? string(datasetValues.get("source_a"), "source_a") : string(datasetValues.get("source_b"), "source_b");
            int sourceOrdinal = index < sourceA ? index : index - sourceA;
            String authority = string(datasetValues.get("authority"), "authority");
            SourceIdentity sourceIdentity = new SourceIdentity(authority, source, "record-" + sourceOrdinal);
            List<IdentityName> names = new ArrayList<>(3);
            boolean ref06CollisionRecord = recipe.equals("ref-06-two-record-repeat-collision")
                    && (index == 0 || index == sourceA);
            String listedValue = recipe.equals("ref-05-multilingual-fixture") ? ref05Pair(index).listed() :
                    ref06CollisionRecord ? "SCREENINGLAB-CONTROLLED-COLLISION" : "benchmark-unused-record-" + index;
            names.add(name(listedValue, source, sourceIdentity.recordId(), "primary"));
            if (ref06CollisionRecord)
                names.add(name("SCREENINGLAB-CONTROLLED-COLLISION", source, sourceIdentity.recordId(), "alias-1"));
            else names.add(name("benchmark-unmatched-alias-" + index + "-1", source, sourceIdentity.recordId(), "alias-1"));
            names.add(name("benchmark-unmatched-alias-" + index + "-2", source, sourceIdentity.recordId(), "alias-2"));
            records.add(new ListedEntity(sourceIdentity, names, List.of(new Designation("benchmark", "synthetic-test"))));
            if (recipe.equals("ref-05-multilingual-fixture")) {
                long identity = index < 100 ? index : index < 500 ? index : index < 600 ? index - 500 : index - 100;
                truthSources.computeIfAbsent(identity, ignored -> new ArrayList<>()).add(sourceIdentity);
            }
        }
        SanctionsDataset dataset = new SanctionsDataset(datasetIdentity, records);
        ScreeningProfile policy = policy(requestDefinition, datasetIdentity);
        // The published suite declares a stable logical ID; runtime-derived compiler provenance stays out of the contract.
        Map<String, Object> fixtureSnapshot = object(fixture.get("snapshot"), "fixture.snapshot");
        SnapshotIdentity snapshotIdentity = new SnapshotIdentity(string(fixtureSnapshot.get("id"), "snapshot.id"), "1");
        CompiledSnapshot snapshot = new SnapshotCompiler().compile(snapshotIdentity, List.of(dataset), List.of(policy), Runtime.version().toString());
        ExpectedOutcomeOracle oracle = new ExpectedOutcomeOracle(List.of(dataset), List.of(policy), snapshotIdentity);
        String recipeId = recipe;
        String truthFingerprint = recipeId.equals("ref-05-multilingual-fixture")
                ? CanonicalSanctionsFingerprint.contentFingerprint(dataset) : null;
        String fixtureOrigin = "handcrafted";
        return new WorkloadMaterial(snapshot, null, ordinal -> {
            ScreeningRequest request = handcraftedRequest(workloadId, requestDefinition, ordinal, recipeId);
            var expected = oracle.evaluate(request);
            RequestTruth truth = null;
            if (truthFingerprint != null) {
                long targetIdentity = ordinal < 100 ? ordinal : ordinal < 500 ? ordinal : ordinal < 600 ? ordinal - 500 : ordinal - 100;
                List<SourceIdentity> sources = List.copyOf(truthSources.get(targetIdentity));
                List<SubjectTruth> subjectTruths = new ArrayList<>();
                for (int position = 0; position < request.subjects().size(); position++) {
                    SubjectId subject = request.subjects().get(position).id();
                    subjectTruths.add(position == 0
                            ? new SubjectTruth(subject, new SyntheticIdentityId(workloadId + "-population", targetIdentity), sources)
                            : new SubjectTruth(subject, new SyntheticIdentityId(workloadId + "-population", 900L + ordinal * 3 + position - 1), List.of()));
                }
                truth = new RequestTruth(request.id(), dataset.identity(), truthFingerprint, subjectTruths);
            }
            return new PortableFixtureCase(ordinal, request, expected, fixtureOrigin, truth);
        }, null, dataset);
    }

    private record NamePair(String request, String listed) { }

    private static NamePair ref05Pair(long ordinal) {
        if (ordinal < 250) {
            String composed = "Élodie Dvořák#" + ordinal;
            String decomposed = "E\u0301lodie Dvor\u030Ca\u0301k#" + ordinal;
            return ordinal % 2 == 0 ? new NamePair(composed, decomposed) : new NamePair(decomposed, composed);
        }
        if (ordinal < 500) {
            long offset = ordinal - 250;
            if (offset < 84) return new NamePair("ΟΣ#" + ordinal, "ος#" + ordinal);
            if (offset < 167) return new NamePair("ΟΣΑ#" + ordinal, "οσα#" + ordinal);
            return new NamePair("ΟΣ#" + ordinal, "οσ#" + ordinal);
        }
        if (ordinal < 750) {
            String[] exact = {"Müller", "Αθηνά", "Мария", "ليلى", "李明"};
            int group = (int) ((ordinal - 500) / 50);
            String value = exact[group] + "#" + ordinal;
            return new NamePair(value, value);
        }
        String[][] nearMiss = {{"Müller", "Muller"}, {"ΟΣ", "οσ"}, {"Мария", "Мария́"}, {"ليلى", "ليلي"}, {"李明", "李名"}};
        int group = (int) ((ordinal - 750) / 50);
        return new NamePair(nearMiss[group][0] + "#" + ordinal, nearMiss[group][1] + "#" + ordinal);
    }

    private static ScreeningRequest handcraftedRequest(String workloadId, Map<String, Object> definition,
            long ordinal, String recipe) {
        Map<String, Object> values = definition;
        String id = string(values.get("workload_id"), "workload_id") + "/request/" + ordinal;
        PolicyReference policy = new PolicyReference(string(object(values.get("policy"), "policy").get("id"), "policy.id"),
                string(object(values.get("policy"), "policy").get("version"), "policy.version"));
        RequestProfile profile = RequestProfile.valueOf(string(values.get("subject_profile"), "subject_profile"));
        String presented = recipe.equals("ref-05-multilingual-fixture") ? ref05Pair(ordinal).request()
                : "SCREENINGLAB-CONTROLLED-COLLISION";
        List<ScreeningSubject> subjects = new ArrayList<>();
        for (int position = 0; position < profile.subjectCount(); position++) {
            SubjectId subjectId = new SubjectId(id + "/subject/" + position);
            String value = position == 0 ? presented : "benchmark-unlisted-request-" + ordinal + "-" + position;
            IdentityName name = name(value, "benchmark-request", id, "name-0");
            SubjectType identityType = SubjectType.PERSON;
            subjects.add(new ScreeningSubject(subjectId, profile.typeAt(position, identityType), profile.roleAt(position), List.of(name)));
        }
        Map<String, Object> timing = values;
        Instant evaluatedAt = Instant.parse(string(timing.get("first_evaluation_time"), "first_evaluation_time"))
                .plusMillis(Math.multiplyExact(ordinal, number(timing.get("evaluation_interval_ms"), "evaluation_interval_ms")));
        return new ScreeningRequest(new RequestId(id), new SourceReference(workloadId + "/activity/" + ordinal),
                new EvaluationContext(evaluatedAt), ScreeningPurpose.valueOf(string(values.get("purpose"), "purpose")),
                policy, subjects);
    }

    private static IdentityName name(String value, String source, String record, String attribute) {
        return new IdentityName(value, new AttributeProvenance(source, record, attribute));
    }

    private static void validateWorkloadResults(String workloadId, Map<String, Object> definition,
            Map<String, Object> requestDefinition, WorkloadMaterial material, List<String> findingsByCase,
            List<Integer> findingCounts, List<Integer> evidenceCounts) {
        if (workloadId.equals("REF-04")) {
            long actual = findingsByCase.stream().filter("finding"::equals).count();
            long expectedRequests = integer(requestDefinition.get("request_count"), workloadId + ".request_count");
            BigDecimal actualRate = BigDecimal.valueOf(actual).divide(BigDecimal.valueOf(expectedRequests), MathContext.DECIMAL64);
            Map<String, Object> target = object(requestDefinition.get("finding_target"), "finding_target");
            BigDecimal requiredRate = new BigDecimal(target.get("minimum_rate").toString());
            long requiredCount = integer(target.get("minimum_requests_with_findings"), "minimum_requests_with_findings");
            if (actual < requiredCount || actualRate.compareTo(requiredRate) < 0)
                throw new IllegalArgumentException("REF-04 finding target not met: " + actual + "/" + expectedRequests + " (" + actualRate + ")");
        } else if (material.syntheticDataset() != null) return;
        else if (workloadId.equals("REF-05")) {
            long positiveExpected = 250 + 167 + 250;
            long actual = findingsByCase.stream().filter("finding"::equals).count();
            if (actual != positiveExpected) throw new IllegalArgumentException("REF-05 positive/negative groups do not match the recipe: " + actual);
        } else if (workloadId.equals("REF-06")) {
            if (findingsByCase.size() != 1000 || findingCounts.stream().anyMatch(count -> count != 2)
                    || evidenceCounts.stream().anyMatch(count -> count != 4))
                throw new IllegalArgumentException("REF-06 must produce exactly two findings and four evidence occurrences per request");
        }
    }

    private static void writeArchive(Path repository, Path fixtures, List<Path> suites, Path archive) throws IOException {
        Files.createDirectories(archive.getParent());
        Path temporary = archive.resolveSibling(archive.getFileName() + ".tmp");
        if (Files.exists(temporary)) throw new IllegalArgumentException("temporary archive path already exists: " + temporary);
        List<Path> files = new ArrayList<>();
        files.addAll(suites);
        try (var paths = Files.walk(fixtures)) { files.addAll(paths.filter(Files::isRegularFile).toList()); }
        Path handcrafted = repository.resolve("docs/conformance/handcrafted");
        try (var paths = Files.walk(handcrafted)) { files.addAll(paths.filter(Files::isRegularFile).toList()); }
        files.sort(java.util.Comparator.comparing(path -> archiveEntry(repository, fixtures, path)));
        List<String> inventory = new ArrayList<>();
        for (Path file : files) inventory.add(PortableFixtureCodec.sha256(file) + "  " + archiveEntry(repository, fixtures, file));
        try (var stream = new ZipOutputStream(new BufferedOutputStream(Files.newOutputStream(temporary)))) {
            stream.setLevel(9);
            for (Path file : files) addZipEntry(stream, file, archiveEntry(repository, fixtures, file));
            byte[] sums = (String.join("\n", inventory) + "\n").getBytes(StandardCharsets.UTF_8);
            ZipEntry entry = new ZipEntry("SHA256SUMS");
            entry.setTime(0);
            stream.putNextEntry(entry);
            stream.write(sums);
            stream.closeEntry();
        } catch (IOException | RuntimeException exception) {
            Files.deleteIfExists(temporary);
            throw exception;
        }
        Files.move(temporary, archive, StandardCopyOption.ATOMIC_MOVE);
    }

    private static void addZipEntry(ZipOutputStream zip, Path file, String name) throws IOException {
        ZipEntry entry = new ZipEntry(name);
        entry.setTime(0);
        zip.putNextEntry(entry);
        Files.copy(file, zip);
        zip.closeEntry();
    }

    private static String archiveEntry(Path repository, Path fixtures, Path file) {
        if (file.startsWith(fixtures)) return "benchmarks/fixtures/" + fixtures.relativize(file).toString().replace('\\', '/');
        if (file.startsWith(repository.resolve("docs/conformance/handcrafted")))
            return "docs/conformance/handcrafted/" + repository.resolve("docs/conformance/handcrafted").relativize(file).toString().replace('\\', '/');
        return "benchmarks/suites/" + file.getFileName();
    }

    private static Path resolveWithin(Path root, String relative) {
        Path input = Path.of(relative);
        if (input.isAbsolute() || input.normalize().startsWith("..") || relative.contains("\\"))
            throw new IllegalArgumentException("unsafe fixture path: " + relative);
        Path result = root.resolve(input).normalize();
        if (!result.startsWith(root)) throw new IllegalArgumentException("fixture path escapes root: " + relative);
        return result;
    }

    private static Object parse(Path path) throws IOException { return FixtureJson.parse(Files.readString(path, StandardCharsets.UTF_8)); }
    @SuppressWarnings("unchecked") private static Map<String, Object> object(Object value, String path) {
        if (!(value instanceof Map<?, ?> map)) throw new IllegalArgumentException(path + " must be an object");
        return (Map<String, Object>) map;
    }
    @SuppressWarnings("unchecked") private static List<Object> array(Object value, String path) {
        if (!(value instanceof List<?> list)) throw new IllegalArgumentException(path + " must be an array");
        return (List<Object>) list;
    }
    private static String string(Object value, String path) {
        if (!(value instanceof String text)) throw new IllegalArgumentException(path + " must be a string");
        return text;
    }
    private static long number(Object value, String path) {
        if (!(value instanceof Long number)) throw new IllegalArgumentException(path + " must be an integer");
        return number;
    }
    private static int integer(Object value, String path) { return Math.toIntExact(number(value, path)); }

    private record WorkloadMaterial(CompiledSnapshot snapshot, String workloadFingerprint,
            java.util.function.LongFunction<PortableFixtureCase> caseAt,
            SyntheticSanctionsDataset syntheticDataset, SanctionsDataset handcraftedDataset) { }
}
