package screeninglab.lab.console;

import java.io.IOException;
import java.nio.file.Path;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.input.ScreeningSubject;
import screeninglab.domain.sanctions.ListedEntity;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.lab.session.LaboratoryConfigFile;
import screeninglab.lab.session.LaboratoryConfiguration;
import screeninglab.lab.session.LaboratorySession;
import screeninglab.lab.synthetic.population.SyntheticIdentity;
import screeninglab.lab.synthetic.sanctions.SyntheticSanctionsDataset;
import screeninglab.lab.workload.GeneratedRequest;
import screeninglab.lab.workload.RequestTruth;
import screeninglab.lab.workload.Scenario;
import screeninglab.lab.workload.SubjectTruth;
import screeninglab.lab.workload.SyntheticWorkload;
import screeninglab.domain.policy.ScreeningProfile;
import screeninglab.normalization.NormalizationMode;
import screeninglab.prepared.CompiledSnapshot;
import screeninglab.prepared.CompiledPolicy;
import screeninglab.prepared.PreparedDataset;
import screeninglab.prepared.PreparedEntity;
import screeninglab.screening.reference.ReferenceScreeningEngine;
import screeninglab.domain.outcome.EvaluationAttribution;
import screeninglab.domain.outcome.OutcomeAttribution;
import screeninglab.domain.outcome.ScreeningFinding;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.domain.outcome.MatchingEvidence;
import screeninglab.domain.outcome.UnavailableAttribution;
import screeninglab.lab.execution.RunSummary;
import screeninglab.lab.execution.SequentialExecutionHarness;
import screeninglab.lab.fixtures.FixtureMismatch;
import screeninglab.lab.fixtures.FixtureVerificationSummary;
import screeninglab.lab.fixtures.PortableFixtureExporter;
import screeninglab.lab.fixtures.PortableFixtureVerifier;

/** Command semantics shared by the REPL and headless CLI. */
public final class LaboratoryCommands {
    private final LaboratorySession session;

    public LaboratoryCommands(LaboratorySession session) {
        this.session = Objects.requireNonNull(session, "session");
    }

    /** Supplies only the in-process prerequisites needed for one headless command. */
    public void prepareHeadless(List<String> tokens) {
        if (tokens.isEmpty()) return;
        String command = tokens.get(0).toLowerCase(java.util.Locale.ROOT);
        String operation = tokens.size() > 1 ? tokens.get(1).toLowerCase(java.util.Locale.ROOT) : "";
        if (command.equals("dataset") && operation.equals("summary") && tokens.size() == 2) {
            if (!session.datasetReady()) session.generateDataset();
        } else if (command.equals("dataset") && operation.equals("inspect") && tokens.size() == 3) {
            int ordinal = parseInt(tokens.get(2), "ordinal");
            if (ordinal < 0 || ordinal >= session.configuration().dataset().recordCount()) {
                throw new IndexOutOfBoundsException("dataset record ordinal out of range: " + ordinal);
            }
            if (!session.datasetReady()) session.generateDataset();
        } else if (command.equals("workload") && operation.equals("prepare") && tokens.size() == 2) {
            if (!session.datasetReady()) session.generateDataset();
        } else if (command.equals("workload") && (operation.equals("summary") || operation.equals("fingerprint"))
                && tokens.size() == 2) {
            if (!session.datasetReady()) session.generateDataset();
            if (!session.workloadReady()) session.prepareWorkload();
        } else if (command.equals("workload") && operation.equals("inspect") && tokens.size() == 3) {
            long ordinal = parseLong(tokens.get(2), "ordinal");
            if (ordinal < 0 || ordinal >= session.configuration().workload().requestCount()) {
                throw new IndexOutOfBoundsException("request ordinal out of range: " + ordinal);
            }
            if (!session.datasetReady()) session.generateDataset();
            if (!session.workloadReady()) session.prepareWorkload();
        } else if (command.equals("truth") && tokens.size() == 3 && tokens.get(1).equalsIgnoreCase("inspect")) {
            long ordinal = parseLong(tokens.get(2), "ordinal");
            if (ordinal < 0 || ordinal >= session.configuration().workload().requestCount()) {
                throw new IndexOutOfBoundsException("request ordinal out of range: " + ordinal);
            }
            if (!session.datasetReady()) session.generateDataset();
            if (!session.workloadReady()) session.prepareWorkload();
        } else if (command.equals("snapshot") && operation.equals("inspect")) {
            if (tokens.size() != 3 && tokens.size() != 4) throw usage("snapshot inspect <record-ordinal> | <mode> <record-ordinal>");
            if (tokens.size() == 4) enumToken(NormalizationMode.class, tokens.get(2), "normalization mode");
            int ordinal = parseInt(tokens.get(tokens.size() - 1), "record ordinal");
            if (ordinal < 0 || ordinal >= session.configuration().dataset().recordCount())
                throw new IndexOutOfBoundsException("record ordinal out of range: " + ordinal);
            if (!session.datasetReady()) session.generateDataset();
            if (!session.snapshotReady()) session.compileSnapshot();
        } else if ((command.equals("snapshot") && (operation.equals("compile") || operation.equals("summary")))
                || (command.equals("policy") && operation.equals("validate"))) {
            if (!session.datasetReady()) session.generateDataset();
            if (command.equals("snapshot") && operation.equals("summary") && !session.snapshotReady()) session.compileSnapshot();
        } else if (command.equals("engine") && (operation.equals("prepare") || operation.equals("summary"))
                && tokens.size() == 2) {
            if (!session.datasetReady()) session.generateDataset();
            if (!session.snapshotReady()) session.compileSnapshot();
            if (operation.equals("summary") && !session.engineReady()) session.prepareEngine();
        } else if (command.equals("screen") && tokens.size() == 2) {
            long ordinal = parseLong(tokens.get(1), "ordinal");
            if (ordinal < 0 || ordinal >= session.configuration().workload().requestCount())
                throw new IndexOutOfBoundsException("request ordinal out of range: " + ordinal);
            if (!session.datasetReady()) session.generateDataset();
            if (!session.snapshotReady()) session.compileSnapshot();
            if (!session.workloadReady()) session.prepareWorkload();
            if (!session.engineReady()) session.prepareEngine();
        } else if (command.equals("run")) {
            parseRange(tokens.subList(1, tokens.size()), session.configuration().workload().requestCount(), "run [start count]");
            prepareExecutionPrerequisites();
        } else if (command.equals("fixtures") && operation.equals("export")) {
            if (tokens.size() != 3 && tokens.size() != 5) throw usage("fixtures export <directory> [start count]");
            parseRange(tokens.subList(3, tokens.size()), session.configuration().workload().requestCount(), "fixtures export <directory> [start count]");
            prepareExecutionPrerequisites();
        }
    }

    public Result execute(List<String> tokens, boolean json) throws IOException {
        if (tokens.isEmpty()) return Result.output("", envelope("empty", "null", json), false);
        String command = tokens.get(0).toLowerCase(java.util.Locale.ROOT);
        List<String> args = tokens.subList(1, tokens.size());
        return switch (command) {
            case "help" -> help(args, json);
            case "status" -> status(args, json);
            case "config" -> config(args, json);
            case "population" -> population(args, json);
            case "dataset" -> dataset(args, json);
            case "workload" -> workload(args, json);
            case "truth" -> truth(args, json);
            case "policy" -> policy(args, json);
            case "normalize" -> normalize(args, json);
            case "compare" -> compare(args, json);
            case "snapshot" -> snapshot(args, json);
            case "engine" -> engine(args, json);
            case "screen" -> screen(args, json);
            case "run" -> run(args, json);
            case "fixtures" -> fixtures(args, json);
            case "quit", "exit" -> {
                requireCount(args, 0, "quit");
                yield Result.output("Goodbye.", envelope("quit", "{\"quit\":true}", json), true);
            }
            default -> throw new IllegalArgumentException("unknown command: " + tokens.get(0) + "; run 'help'");
        };
    }

    public static String helpText(String command) {
        if (command == null || command.isEmpty()) {
            return "Commands:\n"
                    + "  help [command]                 Show command help\n"
                    + "  status                         Show configuration and readiness\n"
                    + "  config show|set|load|save|reset\n"
                    + "  population inspect <ordinal>  Generate one population identity\n"
                    + "  dataset generate|summary|inspect <ordinal>\n"
                    + "  workload prepare|summary|inspect <ordinal>|fingerprint\n"
                    + "  policy list|show <id> [version]|validate\n"
                    + "  normalize <mode> <name>       Show a comparison value\n"
                    + "  compare <mode> <a> <b>        Compare normalized values\n"
                    + "  snapshot compile|summary|inspect <selector>\n"
                    + "  engine prepare|summary\n"
                    + "  screen <ordinal>              Evaluate one prepared workload request\n"
                    + "  run [start count]              Sequentially screen and summarize a workload range\n"
                    + "  fixtures export <dir> [start count]\n"
                    + "  fixtures verify <dir>         Verify a portable fixture bundle\n"
                    + "  truth inspect <ordinal>       Show separate identity ground truth\n"
                    + "  quit                           Leave the laboratory\n"
                    + "Ordinals are zero-based; run and export ranges require a positive count. Dataset, workload, snapshot and engine readiness is shown by 'status'.";
        }
        return switch (command) {
            case "status" -> "status: shows active configuration and dataset, workload, snapshot and engine readiness.";
            case "config" -> "config show; config set <key> <value>; config load <file>; config save <file> [--force]; config reset. Scenario counts determine workload request count. Files use schema-versioned UTF-8 properties.";
            case "population" -> "population inspect <ordinal>: generates one identity directly; valid range is 0 through population size minus one.";
            case "dataset" -> "dataset generate; dataset summary; dataset inspect <ordinal>. Generation replaces the active dataset and clears prepared workload state.";
            case "workload" -> "workload prepare; workload summary; workload inspect <ordinal>; workload fingerprint. Fingerprinting streams the full workload only when explicitly requested.";
            case "truth" -> "truth inspect <ordinal>: shows synthetic identity and source-record associations separately from canonical request inspection.";
            case "policy" -> "policy list; policy show <id> [version]; policy validate (against the active or generated dataset).";
            case "normalize" -> "normalize <IDENTITY|NFC_LOWER_ROOT> <name>: show the original and comparison value.";
            case "compare" -> "compare <IDENTITY|NFC_LOWER_ROOT> <a> <b>: compare normalized Java strings.";
            case "snapshot" -> "snapshot compile; snapshot summary; snapshot inspect <record-ordinal> [or <mode> <record-ordinal> when selection is ambiguous]. Compilation is sequential and bounded.";
            case "engine" -> "engine prepare: bind the reference engine to the current compiled snapshot; engine summary: show engine and snapshot identity.";
            case "screen" -> "screen <ordinal>: evaluate one prepared workload request. Requires dataset, compiled snapshot, workload and engine preparation in the REPL.";
            case "run" -> "run [start count]: screen a positive-count range sequentially. REPL requires prepared dataset, snapshot, workload and engine.";
            case "fixtures" -> "fixtures export <directory> [start count]; fixtures verify <directory>. Export refuses an existing destination; verify recompiles without changing active laboratory state.";
            case "help" -> "help [command]: list commands or show help for one command.";
            case "quit", "exit" -> "quit: exit the REPL cleanly.";
            default -> throw new IllegalArgumentException("no help for command: " + command);
        };
    }

    private Result help(List<String> args, boolean json) {
        if (args.size() > 1) throw usage("help [command]");
        String topic = args.isEmpty() ? "" : args.get(0).toLowerCase(java.util.Locale.ROOT);
        String text = helpText(topic);
        return Result.output(text, envelope("help", object("text", text), json), false);
    }

    private Result status(List<String> args, boolean json) {
        requireCount(args, 0, "status");
        LaboratoryConfiguration c = session.configuration();
        String data = "{\"populationConfiguration\":{\"id\":" + quote(c.population().populationId())
                + ",\"populationSize\":" + (c.population().peopleCount() + (long)c.population().organisationCount())
                + "},\"datasetConfiguration\":{\"id\":" + quote(c.dataset().identity().datasetId())
                + ",\"version\":" + quote(c.dataset().identity().version()) + ",\"sourceRecords\":" + c.dataset().recordCount()
                + "},\"datasetReady\":" + session.datasetReady()
                + ",\"activeDatasetId\":" + (session.datasetReady() ? quote(c.dataset().identity().datasetId()) : "null")
                + ",\"workloadConfiguration\":{\"id\":" + quote(c.workload().workloadId())
                + ",\"requests\":" + c.workload().requestCount() + ",\"profile\":" + quote(c.workload().profile().name()) + "}"
                + ",\"workloadReady\":" + session.workloadReady()
                + ",\"snapshotReady\":" + session.snapshotReady()
                + ",\"snapshotSemanticFingerprint\":" + (session.snapshotReady() ? quote(session.snapshot().manifest().semanticFingerprint()) : "null")
                + ",\"engineReady\":" + session.engineReady()
                + ",\"engineIdentity\":" + (session.engineReady() ? "{\"name\":" + quote(session.engine().identity().name())
                        + ",\"version\":" + quote(session.engine().identity().version()) + "}" : "null")
                + ",\"engineSnapshot\":" + (session.engineReady() ? "{\"snapshotId\":" + quote(session.engine().snapshot().snapshotId())
                        + ",\"version\":" + quote(session.engine().snapshot().version()) + "}" : "null")
                + ",\"preparedRequests\":" + (session.workloadReady() ? session.workload().size() : "null") + "}";
        String human = "Population: " + c.population().populationId() + " ("
                + (c.population().peopleCount() + (long)c.population().organisationCount()) + " identities)\n"
                + "Dataset configuration: " + c.dataset().identity().datasetId() + ":" + c.dataset().identity().version()
                + " (" + c.dataset().recordCount() + " source records); "
                + (session.datasetReady() ? "active" : "not generated") + "\n"
                + "Workload configuration: " + c.workload().workloadId() + " (" + c.workload().requestCount()
                + " requests, " + c.workload().profile() + "); "
                + (session.workloadReady() ? "prepared" : "not prepared");
        human += "\nSnapshot: " + (session.snapshotReady() ? "compiled " + session.snapshot().manifest().semanticFingerprint() : "not compiled");
        human += "\nEngine: " + (session.engineReady() ? session.engine().identity().name() + ":"
                + session.engine().identity().version() + " bound to " + session.engine().snapshot().snapshotId()
                + ":" + session.engine().snapshot().version() : "not prepared");
        return Result.output(human, envelope("status", data, json), false);
    }

    private Result config(List<String> args, boolean json) throws IOException {
        if (args.isEmpty()) throw usage("config show|set|load|save|reset");
        String action = args.get(0).toLowerCase(java.util.Locale.ROOT);
        switch (action) {
            case "show" -> {
                requireCount(args.subList(1, args.size()), 0, "config show");
                Map<String, String> values = LaboratoryConfigFile.values(session.configuration());
                StringBuilder data = new StringBuilder("{\"schemaVersion\":\"" + LaboratoryConfiguration.SCHEMA_VERSION + "\",\"values\":{");
                boolean first = true;
                for (Map.Entry<String, String> entry : new java.util.TreeMap<>(values).entrySet()) {
                    if (!first) data.append(',');
                    first = false;
                    data.append(quote(entry.getKey())).append(':').append(quote(entry.getValue()));
                }
                data.append(",\"workload.requests\":").append(session.configuration().workload().requestCount()).append("}}");
                String human = values.entrySet().stream().sorted(Map.Entry.comparingByKey())
                        .map(e -> e.getKey() + "=" + e.getValue()).collect(java.util.stream.Collectors.joining("\n"))
                        + "\nworkload.requests=" + session.configuration().workload().requestCount();
                return Result.output(human, envelope("config show", data.toString(), json), false);
            }
            case "set" -> {
                if (args.size() != 3) throw usage("config set <key> <value>");
                LaboratoryConfiguration updated = session.configuration().withValue(args.get(1), args.get(2));
                session.setConfiguration(updated);
                return simple("config set", "Updated " + args.get(1) + ". Readiness reflects invalidated generated values.",
                        "{\"key\":" + quote(args.get(1)) + ",\"value\":" + quote(args.get(2)) + "}", json);
            }
            case "load" -> {
                if (args.size() != 2) throw usage("config load <file>");
                LaboratoryConfiguration loaded = LaboratoryConfigFile.read(Path.of(args.get(1)));
                session.setConfiguration(loaded);
                return simple("config load", "Loaded validated configuration from " + args.get(1) + ".",
                        "{\"path\":" + quote(args.get(1)) + "}", json);
            }
            case "save" -> {
                if (args.size() < 2 || args.size() > 3 || (args.size() == 3 && !args.get(2).equals("--force"))) {
                    throw usage("config save <file> [--force]");
                }
                boolean force = args.size() == 3;
                LaboratoryConfigFile.write(Path.of(args.get(1)), session.configuration(), force);
                return simple("config save", "Saved configuration to " + args.get(1) + (force ? " (overwrite authorized)." : "."),
                        "{\"path\":" + quote(args.get(1)) + ",\"overwritten\":" + force + "}", json);
            }
            case "reset" -> {
                requireCount(args.subList(1, args.size()), 0, "config reset");
                session.reset();
                return simple("config reset", "Restored default configuration; dependent generated values were invalidated.",
                        "{\"reset\":true}", json);
            }
            default -> throw new IllegalArgumentException("unknown config operation: " + args.get(0));
        }
    }

    private Result population(List<String> args, boolean json) {
        if (args.size() != 2 || !args.get(0).equalsIgnoreCase("inspect")) throw usage("population inspect <ordinal>");
        long ordinal = parseLong(args.get(1), "ordinal");
        SyntheticIdentity identity = session.population().identityAt(ordinal);
        String data = "{\"ordinal\":" + ordinal + ",\"id\":" + quote(identity.id().populationId() + ":" + identity.id().ordinal())
                + ",\"type\":" + quote(identity.type().name()) + ",\"primaryName\":" + quote(identity.primaryName())
                + ",\"aliases\":" + strings(identity.aliases()) + "}";
        String human = ordinal + " " + identity.type() + " " + identity.primaryName() + "\nAliases: " + String.join("; ", identity.aliases());
        return Result.output(human, envelope("population inspect", data, json), false);
    }

    private Result dataset(List<String> args, boolean json) {
        if (args.isEmpty()) throw usage("dataset generate|summary|inspect <ordinal>");
        return switch (args.get(0).toLowerCase(java.util.Locale.ROOT)) {
            case "generate" -> {
                requireCount(args.subList(1, args.size()), 0, "dataset generate");
                SyntheticSanctionsDataset generated = session.generateDataset();
                yield simple("dataset generate", "Generated and activated dataset " + generated.canonicalDataset().identity().datasetId()
                        + " with " + generated.sourceRecordCount() + " source records.",
                        "{\"datasetId\":" + quote(generated.canonicalDataset().identity().datasetId())
                                + ",\"records\":" + generated.sourceRecordCount() + "}", json);
            }
            case "summary" -> {
                requireCount(args.subList(1, args.size()), 0, "dataset summary");
                SyntheticSanctionsDataset d = session.requireDataset();
                var c = d.configuration();
                String data = "{\"datasetId\":" + quote(c.identity().datasetId()) + ",\"version\":" + quote(c.identity().version())
                        + ",\"sourceARecords\":" + c.sourceARecordCount() + ",\"sourceBRecords\":" + c.sourceBRecordCount()
                        + ",\"sourceRecords\":" + d.sourceRecordCount() + ",\"distinctIdentities\":" + d.distinctIdentityCount()
                        + ",\"overlap\":" + c.overlapCount() + ",\"aliasesPerRecord\":" + c.aliasesPerRecord()
                        + ",\"searchableNames\":" + d.searchableNameEntryCount()
                        + ",\"configurationFingerprint\":" + quote(d.configurationFingerprint())
                        + ",\"contentFingerprint\":" + quote(d.contentFingerprint()) + "}";
                String human = "Dataset " + c.identity().datasetId() + " v" + c.identity().version() + "\n"
                        + "Records: " + c.sourceA() + "=" + c.sourceARecordCount() + ", " + c.sourceB() + "=" + c.sourceBRecordCount()
                        + " (" + d.sourceRecordCount() + " total)\nDistinct identities: " + d.distinctIdentityCount()
                        + "; overlap: " + c.overlapCount() + "; aliases/record: " + c.aliasesPerRecord()
                        + "\nSearchable names: " + d.searchableNameEntryCount() + "\nConfiguration fingerprint: "
                        + d.configurationFingerprint() + "\nContent fingerprint: " + d.contentFingerprint();
                yield Result.output(human, envelope("dataset summary", data, json), false);
            }
            case "inspect" -> {
                if (args.size() != 2) throw usage("dataset inspect <ordinal>");
                int ordinal = parseInt(args.get(1), "ordinal");
                SyntheticSanctionsDataset d = session.requireDataset();
                if (ordinal < 0 || ordinal >= d.canonicalDataset().entities().size()) {
                    throw new IndexOutOfBoundsException("dataset record ordinal out of range: " + ordinal);
                }
                ListedEntity entity = d.canonicalDataset().entities().get(ordinal);
                String data = entityJson(ordinal, entity);
                String human = "Record " + ordinal + "\n" + entity.identity() + "\n"
                        + entity.names().stream().map(n -> "  " + n.value() + " [" + n.provenance() + "]")
                                .collect(java.util.stream.Collectors.joining("\n"))
                        + "\nDesignations: " + entity.designations();
                yield Result.output(human, envelope("dataset inspect", data, json), false);
            }
            default -> throw new IllegalArgumentException("unknown dataset operation: " + args.get(0));
        };
    }

    private Result workload(List<String> args, boolean json) {
        if (args.isEmpty()) throw usage("workload prepare|summary|inspect <ordinal>|fingerprint");
        return switch (args.get(0).toLowerCase(java.util.Locale.ROOT)) {
            case "prepare" -> {
                requireCount(args.subList(1, args.size()), 0, "workload prepare");
                SyntheticWorkload prepared = session.prepareWorkload();
                yield simple("workload prepare", "Prepared " + prepared.size() + " random-access requests.",
                        "{\"requests\":" + prepared.size() + ",\"configurationFingerprint\":"
                                + quote(prepared.configurationFingerprint()) + "}", json);
            }
            case "summary" -> {
                requireCount(args.subList(1, args.size()), 0, "workload summary");
                SyntheticWorkload w = session.requireWorkload();
                var c = w.configuration();
                StringBuilder counts = new StringBuilder("{");
                boolean first = true;
                for (Scenario scenario : Scenario.values()) {
                    if (!first) counts.append(',');
                    first = false;
                    counts.append(quote(scenario.name())).append(':').append(c.scenarioCounts().get(scenario));
                }
                counts.append('}');
                String data = "{\"workloadId\":" + quote(c.workloadId()) + ",\"requests\":" + w.size()
                        + ",\"profile\":" + quote(c.profile().name()) + ",\"policy\":"
                        + quote(c.policy().policyId() + ":" + c.policy().version()) + ",\"purpose\":" + quote(c.purpose().name())
                        + ",\"firstEvaluationTime\":" + quote(c.firstEvaluationTime().toString())
                        + ",\"evaluationIntervalMillis\":" + c.evaluationIntervalMillis() + ",\"scenarioCounts\":" + counts
                        + ",\"configurationFingerprint\":" + quote(w.configurationFingerprint()) + "}";
                String human = "Workload " + c.workloadId() + ": " + w.size() + " requests; profile " + c.profile()
                        + "; policy " + c.policy().policyId() + ":" + c.policy().version() + "\nEvaluation begins "
                        + c.firstEvaluationTime() + "; interval " + c.evaluationIntervalMillis() + " ms\nScenario counts:\n"
                        + java.util.Arrays.stream(Scenario.values()).map(s -> "  " + s + "=" + c.scenarioCounts().get(s))
                                .collect(java.util.stream.Collectors.joining("\n"))
                        + "\nConfiguration fingerprint: " + w.configurationFingerprint();
                yield Result.output(human, envelope("workload summary", data, json), false);
            }
            case "inspect" -> {
                if (args.size() != 2) throw usage("workload inspect <ordinal>");
                long ordinal = parseLong(args.get(1), "ordinal");
                GeneratedRequest generated = session.requireWorkload().requestAt(ordinal);
                String data = requestJson(generated);
                yield Result.output(requestHuman(generated), envelope("workload inspect", data, json), false);
            }
            case "fingerprint" -> {
                requireCount(args.subList(1, args.size()), 0, "workload fingerprint");
                SyntheticWorkload w = session.requireWorkload();
                String fingerprint = w.contentFingerprint();
                yield simple("workload fingerprint", "Full workload content fingerprint: " + fingerprint,
                        "{\"contentFingerprint\":" + quote(fingerprint) + "}", json);
            }
            default -> throw new IllegalArgumentException("unknown workload operation: " + args.get(0));
        };
    }

    private Result policy(List<String> args, boolean json) {
        if (args.isEmpty()) throw usage("policy list|show <id> [version]|validate");
        return switch (args.get(0).toLowerCase(java.util.Locale.ROOT)) {
            case "list" -> {
                requireCount(args.subList(1, args.size()), 0, "policy list");
                String data = "[" + session.configuration().policies().stream().map(p ->
                        "{\"id\":" + quote(p.identity().policyId()) + ",\"version\":" + quote(p.identity().version())
                                + ",\"normalizationMode\":" + quote(p.normalizationMode().name()) + "}")
                        .collect(java.util.stream.Collectors.joining(",")) + "]";
                String human = session.configuration().policies().stream().map(p -> p.identity().policyId() + ":"
                        + p.identity().version() + " (" + p.normalizationMode() + ")")
                        .collect(java.util.stream.Collectors.joining("\n"));
                yield simple("policy list", human, data, json);
            }
            case "show" -> {
                if (args.size() < 2 || args.size() > 3) throw usage("policy show <id> [version]");
                List<ScreeningProfile> found = session.configuration().policies().stream()
                        .filter(p -> p.identity().policyId().equals(args.get(1)))
                        .filter(p -> args.size() == 2 || p.identity().version().equals(args.get(2))).toList();
                if (found.isEmpty()) throw new IllegalArgumentException("unknown policy: " + args.get(1));
                if (found.size() != 1) throw new IllegalArgumentException("ambiguous policy; specify a version");
                ScreeningProfile p = found.get(0);
                CompiledPolicyView view = new CompiledPolicyView(p);
                yield simple("policy show", view.human(), view.json(), json);
            }
            case "validate" -> {
                requireCount(args.subList(1, args.size()), 0, "policy validate");
                CompiledSnapshot checked = session.validatePolicies();
                yield simple("policy validate", "Policies valid for the active canonical dataset ("
                        + checked.manifest().policies().size() + " policies).",
                        "{\"valid\":true,\"policyCount\":" + checked.manifest().policies().size() + "}", json);
            }
            default -> throw new IllegalArgumentException("unknown policy operation: " + args.get(0));
        };
    }

    private Result normalize(List<String> args, boolean json) {
        if (args.size() != 2) throw usage("normalize <mode> <name>");
        NormalizationMode mode = enumToken(NormalizationMode.class, args.get(0), "normalization mode");
        String value = mode.normalize(args.get(1));
        return simple("normalize", "Mode: " + mode + "; original: " + args.get(1) + "; comparison: " + value,
                "{\"mode\":" + quote(mode.name()) + ",\"version\":" + quote(mode.version())
                        + ",\"original\":" + quote(args.get(1)) + ",\"comparison\":" + quote(value) + "}", json);
    }

    private Result compare(List<String> args, boolean json) {
        if (args.size() != 3) throw usage("compare <mode> <a> <b>");
        NormalizationMode mode = enumToken(NormalizationMode.class, args.get(0), "normalization mode");
        String a = mode.normalize(args.get(1));
        String b = mode.normalize(args.get(2));
        boolean equal = a.equals(b);
        return simple("compare", "Comparison: " + (equal ? "equal" : "different") + " (" + mode + ")",
                "{\"mode\":" + quote(mode.name()) + ",\"left\":" + quote(a) + ",\"right\":"
                        + quote(b) + ",\"equal\":" + equal + "}", json);
    }

    private Result snapshot(List<String> args, boolean json) {
        if (args.isEmpty()) throw usage("snapshot compile|summary|inspect <mode> <record-ordinal>");
        return switch (args.get(0).toLowerCase(java.util.Locale.ROOT)) {
            case "compile" -> {
                requireCount(args.subList(1, args.size()), 0, "snapshot compile");
                CompiledSnapshot compiled = session.compileSnapshot();
                yield snapshotResult("snapshot compile", compiled, json);
            }
            case "summary" -> {
                requireCount(args.subList(1, args.size()), 0, "snapshot summary");
                if (!session.snapshotReady()) throw new IllegalStateException("no compiled snapshot; run 'snapshot compile' first");
                yield snapshotResult("snapshot summary", session.snapshot(), json);
            }
            case "inspect" -> {
                if (args.size() != 2 && args.size() != 3) throw usage("snapshot inspect <record-ordinal> | <mode> <record-ordinal>");
                if (!session.snapshotReady()) throw new IllegalStateException("no compiled snapshot; run 'snapshot compile' first");
                NormalizationMode mode = args.size() == 3 ? enumToken(NormalizationMode.class, args.get(1), "normalization mode") : null;
                int ordinal = parseInt(args.get(args.size() - 1), "record ordinal");
                List<PreparedDataset> matches = session.snapshot().datasets().stream()
                        .filter(d -> mode == null || d.normalizationMode() == mode).toList();
                if (matches.size() != 1) throw new IllegalArgumentException("dataset selection is ambiguous; specify a normalization mode");
                PreparedDataset dataset = matches.get(0);
                if (ordinal < 0 || ordinal >= dataset.entities().size()) throw new IndexOutOfBoundsException("record ordinal out of range: " + ordinal);
                PreparedEntity entity = dataset.entities().get(ordinal);
                String names = entity.names().stream().map(n -> "{\"original\":" + quote(n.original().value())
                        + ",\"comparison\":" + quote(n.comparisonValue()) + ",\"source\":"
                        + quote(n.original().provenance().source()) + ",\"recordReference\":"
                        + quote(n.original().provenance().recordReference()) + ",\"attributeReference\":"
                        + quote(n.original().provenance().attributeReference()) + "}").collect(java.util.stream.Collectors.joining(","));
                String data = "{\"datasetId\":" + quote(dataset.identity().datasetId()) + ",\"datasetVersion\":"
                        + quote(dataset.identity().version()) + ",\"mode\":" + quote(mode.name()) + ",\"ordinal\":"
                        + ordinal + ",\"sourceIdentity\":" + sourceIdentity(entity.original().identity()) + ",\"names\":[" + names + "]}";
                yield simple("snapshot inspect", "Prepared record " + ordinal + " in " + dataset.identity() + " (" + mode + ")\n"
                        + entity.names().stream().map(n -> n.original().value() + " => " + n.comparisonValue())
                                .collect(java.util.stream.Collectors.joining("\n")), data, json);
            }
            default -> throw new IllegalArgumentException("unknown snapshot operation: " + args.get(0));
        };
    }

    private Result snapshotResult(String command, CompiledSnapshot snapshot, boolean json) {
        var m = snapshot.manifest();
        List<String> modes = snapshot.datasets().stream().map(d -> d.normalizationMode().name()).distinct().sorted().toList();
        int selections = snapshot.policies().values().stream().mapToInt(p -> p.datasets().size()).sum();
        int sharedReferences = Math.max(0, selections - snapshot.datasets().size());
        String datasetManifest = m.datasets().stream().map(d -> "{\"datasetId\":" + quote(d.datasetId())
                + ",\"version\":" + quote(d.version()) + ",\"contentFingerprint\":" + quote(d.contentFingerprint())
                + ",\"normalizationMode\":" + quote(d.normalizationMode()) + ",\"normalizationVersion\":"
                + quote(d.normalizationVersion()) + "}").collect(java.util.stream.Collectors.joining(","));
        String policyManifest = m.policies().stream().map(p -> "{\"policyId\":" + quote(p.policyId())
                + ",\"version\":" + quote(p.version()) + ",\"contentFingerprint\":" + quote(p.contentFingerprint())
                + ",\"matchingStrategies\":" + strings(p.matchingStrategies())
                + ",\"matchingSemanticsVersion\":" + quote(p.matchingSemanticsVersion())
                + ",\"normalizationMode\":" + quote(p.normalizationMode()) + ",\"normalizationVersion\":"
                + quote(p.normalizationVersion()) + "}").collect(java.util.stream.Collectors.joining(","));
        String data = "{\"snapshotId\":" + quote(m.identity().snapshotId()) + ",\"version\":" + quote(m.identity().version())
                + ",\"semanticFingerprint\":" + quote(m.semanticFingerprint()) + ",\"compilerVersion\":"
                + quote(m.compilerVersion()) + ",\"javaRuntimeVersion\":" + quote(m.javaRuntimeVersion())
                + ",\"datasetCount\":" + snapshot.datasets().size() + ",\"policyCount\":" + snapshot.policies().size()
                + ",\"preparedNameCount\":" + snapshot.preparedNameCount() + ",\"normalizationModes\":" + strings(modes)
                + ",\"policyDatasetSelections\":" + selections + ",\"sharedPreparedDatasetReferences\":" + sharedReferences
                + ",\"datasets\":[" + datasetManifest + "],\"policies\":[" + policyManifest + "]}";
        return simple(command, "Snapshot " + m.identity().snapshotId() + ":" + m.identity().version() + "\nSemantic fingerprint: "
                + m.semanticFingerprint() + "\nDatasets: " + snapshot.datasets().size() + "; policies: "
                + snapshot.policies().size() + "; prepared names: " + snapshot.preparedNameCount() + "; modes: " + modes
                + "; shared prepared references: " + sharedReferences, data, json);
    }

    private Result engine(List<String> args, boolean json) {
        if (args.isEmpty()) throw usage("engine prepare|summary");
        return switch (args.get(0).toLowerCase(java.util.Locale.ROOT)) {
            case "prepare" -> {
                requireCount(args.subList(1, args.size()), 0, "engine prepare");
                yield engineResult("engine prepare", session.prepareEngine(), json);
            }
            case "summary" -> {
                requireCount(args.subList(1, args.size()), 0, "engine summary");
                yield engineResult("engine summary", session.requireEngine(), json);
            }
            default -> throw new IllegalArgumentException("unknown engine operation: " + args.get(0));
        };
    }

    private Result engineResult(String command, ReferenceScreeningEngine engine, boolean json) {
        var boundSnapshot = session.snapshot();
        String data = "{\"engineName\":" + quote(engine.identity().name()) + ",\"engineVersion\":"
                + quote(engine.identity().version()) + ",\"snapshotId\":" + quote(engine.snapshot().snapshotId())
                + ",\"snapshotVersion\":" + quote(engine.snapshot().version())
                + ",\"semanticFingerprint\":" + quote(boundSnapshot.manifest().semanticFingerprint()) + "}";
        String human = "Engine " + engine.identity().name() + ":" + engine.identity().version() + "\nBound snapshot: "
                + engine.snapshot().snapshotId() + ":" + engine.snapshot().version() + "\nSemantic fingerprint: "
                + boundSnapshot.manifest().semanticFingerprint();
        return simple(command, human, data, json);
    }

    private Result screen(List<String> args, boolean json) {
        if (args.size() != 1) throw usage("screen <ordinal>");
        long ordinal = parseLong(args.get(0), "ordinal");
        GeneratedRequest generated = session.requireWorkload().requestAt(ordinal);
        ScreeningOutcome outcome = session.requireEngine().evaluate(generated.request());
        return Result.output(outcomeHuman(ordinal, outcome), envelope("screen", outcomeJson(outcome), json), false);
    }

    private static String outcomeJson(ScreeningOutcome outcome) {
        StringBuilder json = new StringBuilder("{\"status\":").append(quote(outcome.status().name()))
                .append(",\"decision\":").append(quote(outcome.decision().name())).append(",\"attribution\":")
                .append(attributionJson(outcome.attribution())).append(",\"findings\":[");
        for (int i = 0; i < outcome.findings().size(); i++) {
            if (i > 0) json.append(',');
            ScreeningFinding finding = outcome.findings().get(i);
            json.append("{\"subjectId\":").append(quote(finding.subjectId().value()))
                    .append(",\"sourceIdentity\":").append(sourceIdentity(finding.listedEntity())).append(",\"evidence\":[");
            for (int j = 0; j < finding.evidence().size(); j++) {
                if (j > 0) json.append(',');
                MatchingEvidence evidence = finding.evidence().get(j);
                json.append("{\"subjectName\":").append(nameEvidenceJson(evidence.subjectName()))
                        .append(",\"listedName\":").append(nameEvidenceJson(evidence.listedName()))
                        .append(",\"strategy\":").append(quote(evidence.strategy().name()))
                        .append(",\"strategyVersion\":").append(quote(evidence.strategy().version())).append('}');
            }
            json.append("]}");
        }
        return json.append("]}").toString();
    }

    private static String attributionJson(OutcomeAttribution attribution) {
        if (attribution instanceof EvaluationAttribution a) {
            return "{\"kind\":\"evaluation\",\"requestId\":" + quote(a.requestId().value())
                    + ",\"evaluatedAt\":" + quote(a.context().evaluatedAt().toString()) + ",\"policyId\":"
                    + quote(a.policy().policyId()) + ",\"policyVersion\":" + quote(a.policy().version())
                    + ",\"snapshotId\":" + quote(a.snapshot().snapshotId()) + ",\"snapshotVersion\":"
                    + quote(a.snapshot().version()) + ",\"engineName\":" + quote(a.engine().name())
                    + ",\"engineVersion\":" + quote(a.engine().version()) + "}";
        }
        return "{\"kind\":\"unavailable\",\"reason\":" + quote(((UnavailableAttribution) attribution).reason()) + "}";
    }

    private static String nameEvidenceJson(IdentityName name) {
        return "{\"value\":" + quote(name.value()) + ",\"provenance\":{\"source\":"
                + quote(name.provenance().source()) + ",\"recordReference\":"
                + quote(name.provenance().recordReference()) + ",\"attributeReference\":"
                + quote(name.provenance().attributeReference()) + "}}";
    }

    private static String outcomeHuman(long ordinal, ScreeningOutcome outcome) {
        StringBuilder human = new StringBuilder("Request ").append(ordinal).append(" -> ")
                .append(outcome.status()).append(" / ").append(outcome.decision()).append('\n');
        if (outcome.attribution() instanceof EvaluationAttribution a) {
            human.append("Attribution: request ").append(a.requestId().value()).append("; policy ")
                    .append(a.policy().policyId()).append(':').append(a.policy().version()).append("; snapshot ")
                    .append(a.snapshot().snapshotId()).append(':').append(a.snapshot().version()).append("; engine ")
                    .append(a.engine().name()).append(':').append(a.engine().version()).append('\n');
        } else {
            human.append("Attribution unavailable: ").append(((UnavailableAttribution) outcome.attribution()).reason()).append('\n');
        }
        for (ScreeningFinding finding : outcome.findings()) {
            human.append("Finding: subject ").append(finding.subjectId().value()).append("; source ")
                    .append(finding.listedEntity().authority()).append('/').append(finding.listedEntity().source())
                    .append('/').append(finding.listedEntity().recordId()).append('\n');
            for (MatchingEvidence evidence : finding.evidence()) {
                human.append("  ").append(evidence.subjectName().value()).append(" == ")
                        .append(evidence.listedName().value()).append(" via ")
                        .append(evidence.strategy()).append(':').append(evidence.strategy().version())
                        .append(" [subject ").append(evidence.subjectName().provenance().source()).append('/')
                        .append(evidence.subjectName().provenance().recordReference()).append('/')
                        .append(evidence.subjectName().provenance().attributeReference()).append("; listed ")
                        .append(evidence.listedName().provenance().source()).append('/')
                        .append(evidence.listedName().provenance().recordReference()).append('/')
                        .append(evidence.listedName().provenance().attributeReference()).append("]\n");
            }
        }
        return human.toString().stripTrailing();
    }

    private Result run(List<String> args, boolean json) {
        long[] range = parseRange(args, session.requireWorkload().size(), "run [start count]");
        RunSummary summary = new SequentialExecutionHarness().execute(session.requireEngine(), session.snapshot(),
                session.requireWorkload(), range[0], range[1], (ordinal, outcome) -> { });
        return simple("run", runHuman(summary), runJson(summary), json);
    }

    private Result fixtures(List<String> args, boolean json) throws IOException {
        if (args.isEmpty()) throw usage("fixtures export <directory> [start count] | verify <directory>");
        return switch (args.getFirst().toLowerCase(java.util.Locale.ROOT)) {
            case "export" -> {
                if (args.size() != 2 && args.size() != 4) throw usage("fixtures export <directory> [start count]");
                long[] range = parseRange(args.subList(2, args.size()), session.requireWorkload().size(),
                        "fixtures export <directory> [start count]");
                new PortableFixtureExporter().export(Path.of(args.get(1)), session.requireEngine(), session.snapshot(),
                        session.requireWorkload(), range[0], range[1]);
                String data = "{\"directory\":" + quote(Path.of(args.get(1)).toAbsolutePath().normalize().toString())
                        + ",\"startOrdinal\":" + range[0] + ",\"caseCount\":" + range[1] + ",\"published\":true}";
                yield simple("fixtures export", "Published " + range[1] + " fixture cases for ordinals "
                        + range[0] + " through " + (range[0] + range[1] - 1) + " to " + args.get(1) + ".", data, json);
            }
            case "verify" -> {
                requireCount(args.subList(1, args.size()), 1, "fixtures verify <directory>");
                FixtureVerificationSummary summary = new PortableFixtureVerifier().verify(Path.of(args.get(1)));
                yield Result.output(verificationHuman(summary), envelope("fixtures verify", verificationJson(summary), json),
                        false, summary.successful() ? 0 : 1);
            }
            default -> throw new IllegalArgumentException("unknown fixtures operation: " + args.getFirst());
        };
    }

    private void prepareExecutionPrerequisites() {
        if (!session.datasetReady()) session.generateDataset();
        if (!session.snapshotReady()) session.compileSnapshot();
        if (!session.workloadReady()) session.prepareWorkload();
        if (!session.engineReady()) session.prepareEngine();
    }

    private static long[] parseRange(List<String> args, long workloadSize, String usage) {
        if (args.size() != 0 && args.size() != 2) throw usage(usage);
        long start = args.isEmpty() ? 0 : parseLong(args.get(0), "start ordinal");
        long count = args.isEmpty() ? workloadSize : parseLong(args.get(1), "count");
        if (start < 0) throw new IllegalArgumentException("start ordinal must be zero or greater");
        if (count <= 0) throw new IllegalArgumentException("count must be positive");
        long end;
        try { end = Math.addExact(start, count); }
        catch (ArithmeticException exception) { throw new IllegalArgumentException("ordinal range overflows", exception); }
        if (end > workloadSize) throw new IndexOutOfBoundsException("request range [" + start + ", " + end
                + ") exceeds workload size " + workloadSize);
        return new long[] { start, count };
    }

    private static String runHuman(RunSummary r) {
        return "Run " + (r.runComplete() ? "COMPLETE" : "ABORTED") + " for ordinals " + r.startOrdinal() + ".."
                + (r.startOrdinal() + r.requestedCount() - 1) + "\nEngine: " + r.engineIdentity()
                + "\nSnapshot: " + r.snapshot().snapshotId() + ":" + r.snapshot().version() + " (" + r.semanticFingerprint() + ")"
                + "\nPolicy: " + r.policy().policyId() + ":" + r.policy().version()
                + "\nWorkload configuration fingerprint: " + r.workloadConfigurationFingerprint()
                + "\nAttempted: " + r.attemptedCount() + "; completed outcomes: " + r.completedCount()
                + "\nStatuses: " + r.statuses() + "\nDecisions: " + r.decisions()
                + "\nSynthetic identity metrics: " + identityMetricsHuman(r.identityMetrics());
    }

    private static String identityMetricsHuman(screeninglab.lab.execution.SyntheticIdentityMetrics m) {
        if (!m.available()) return "unavailable (" + m.unavailableReason() + ")";
        return "eligible pairs=" + m.eligiblePairs() + ", expected positives=" + m.expectedPositivePairs()
                + ", observed findings=" + m.observedPositivePairs() + ", TP=" + m.truePositives()
                + ", FP=" + m.falsePositives() + ", FN=" + m.falseNegatives() + ", TN=" + m.trueNegatives()
                + ", precision=" + m.precision() + ", recall=" + m.recall()
                + "; excluded incomplete/rejected/failed=" + m.excludedIncomplete() + "/"
                + m.excludedRejected() + "/" + m.excludedFailed();
    }

    private static String runJson(RunSummary r) {
        return "{\"runComplete\":" + r.runComplete() + ",\"attribution\":{\"engineIdentity\":" + quote(r.engineIdentity())
                + ",\"snapshotId\":" + quote(r.snapshot().snapshotId()) + ",\"snapshotVersion\":" + quote(r.snapshot().version())
                + ",\"semanticFingerprint\":" + quote(r.semanticFingerprint()) + ",\"policyId\":" + quote(r.policy().policyId())
                + ",\"policyVersion\":" + quote(r.policy().version()) + ",\"workloadConfigurationFingerprint\":"
                + quote(r.workloadConfigurationFingerprint()) + ",\"startOrdinal\":" + r.startOrdinal() + ",\"requestedCount\":"
                + r.requestedCount() + "},\"attemptedCount\":" + r.attemptedCount() + ",\"completedCount\":" + r.completedCount()
                + ",\"statuses\":" + enumCounts(r.statuses()) + ",\"decisions\":" + enumCounts(r.decisions())
                + ",\"syntheticIdentityMetrics\":" + metricsJson(r.identityMetrics()) + "}";
    }

    private static String metricsJson(screeninglab.lab.execution.SyntheticIdentityMetrics m) {
        if (!m.available()) return "{\"available\":false,\"reason\":" + quote(m.unavailableReason()) + "}";
        return "{\"available\":true,\"eligiblePairs\":" + m.eligiblePairs() + ",\"expectedPositivePairs\":"
                + m.expectedPositivePairs() + ",\"observedPositivePairs\":" + m.observedPositivePairs()
                + ",\"truePositives\":" + m.truePositives() + ",\"falsePositives\":" + m.falsePositives()
                + ",\"falseNegatives\":" + m.falseNegatives() + ",\"trueNegatives\":" + m.trueNegatives()
                + ",\"precision\":" + quote(m.precision()) + ",\"recall\":" + quote(m.recall())
                + ",\"excludedIncomplete\":" + m.excludedIncomplete() + ",\"excludedRejected\":"
                + m.excludedRejected() + ",\"excludedFailed\":" + m.excludedFailed() + "}";
    }

    private static String enumCounts(Map<? extends Enum<?>, Long> values) {
        return "{" + values.entrySet().stream().map(e -> quote(e.getKey().name()) + ":" + e.getValue())
                .collect(java.util.stream.Collectors.joining(",")) + "}";
    }

    private static String verificationHuman(FixtureVerificationSummary s) {
        StringBuilder text = new StringBuilder("Fixture verification ").append(s.successful() ? "PASSED" : "FAILED")
                .append("\nCases verified: ").append(s.casesVerified()).append("; mismatches: ").append(s.mismatchCount())
                .append("; engine attribution differences (informational): ").append(s.engineAttributionDifferences())
                .append("\nExpected origins: handcrafted=").append(s.handcraftedCases())
                .append(", reference-generated=").append(s.referenceGeneratedCases());
        for (FixtureMismatch mismatch : s.mismatchExamples()) text.append("\nMismatch at ordinal ").append(mismatch.ordinal())
                .append(' ').append(mismatch.fieldPath()).append(": expected ").append(mismatch.expectedValue())
                .append("; actual ").append(mismatch.actualValue());
        return text.toString();
    }

    private static String verificationJson(FixtureVerificationSummary s) {
        String examples = s.mismatchExamples().stream().map(m -> "{\"ordinal\":" + m.ordinal()
                + ",\"fieldPath\":" + quote(m.fieldPath()) + ",\"expected\":" + quote(m.expectedValue())
                + ",\"actual\":" + quote(m.actualValue()) + ",\"expectedEngine\":" + nullableQuote(m.expectedEngine())
                + ",\"actualEngine\":" + nullableQuote(m.actualEngine()) + "}").collect(java.util.stream.Collectors.joining(","));
        return "{\"successful\":" + s.successful() + ",\"casesVerified\":" + s.casesVerified()
                + ",\"mismatchCount\":" + s.mismatchCount() + ",\"engineAttributionDifferences\":"
                + s.engineAttributionDifferences() + ",\"handcraftedCases\":" + s.handcraftedCases()
                + ",\"referenceGeneratedCases\":" + s.referenceGeneratedCases() + ",\"mismatchExamples\":[" + examples + "]}";
    }

    private static String nullableQuote(String value) { return value == null ? "null" : quote(value); }

    private static <E extends Enum<E>> E enumToken(Class<E> type, String value, String name) {
        try { return Enum.valueOf(type, value.toUpperCase(java.util.Locale.ROOT)); }
        catch (IllegalArgumentException exception) { throw new IllegalArgumentException("unsupported " + name + ": " + value); }
    }

    private record CompiledPolicyView(ScreeningProfile profile) {
        String human() { return profile.identity().policyId() + ":" + profile.identity().version() + "\nApplicable roles: "
                + profile.applicableRoles() + "\nRequired roles: " + profile.requiredRoles() + "\nDatasets: " + profile.datasets()
                + "\nStrategy: " + profile.strategies().stream().map(s -> s.name() + ":" + s.version()).toList()
                + "\nNormalization: " + profile.normalizationMode() + ":"
                + profile.normalizationMode().version(); }
        String json() { return "{\"id\":" + quote(profile.identity().policyId()) + ",\"version\":" + quote(profile.identity().version())
                + ",\"applicableRoles\":" + strings(profile.applicableRoles().stream().map(r -> r.value()).sorted().toList())
                + ",\"requiredRoles\":" + strings(profile.requiredRoles().stream().map(r -> r.value()).sorted().toList())
                + ",\"datasets\":" + strings(profile.datasets().stream().map(d -> d.datasetId() + ":" + d.version()).toList())
                + ",\"strategies\":" + strings(profile.strategies().stream().map(Enum::name).sorted().toList())
                + ",\"matchingSemanticsVersion\":" + quote(screeninglab.domain.policy.MatchingStrategy.EXACT_NAME.version())
                + ",\"matchingStrategies\":" + strings(profile.strategies().stream()
                        .map(s -> s.name() + ":" + s.version()).sorted().toList())
                + ",\"normalizationMode\":" + quote(profile.normalizationMode().name()) + "}"; }
    }

    private Result truth(List<String> args, boolean json) {
        if (args.size() != 2 || !args.get(0).equalsIgnoreCase("inspect")) throw usage("truth inspect <ordinal>");
        long ordinal = parseLong(args.get(1), "ordinal");
        RequestTruth truth = session.requireWorkload().requestAt(ordinal).truth();
        StringBuilder subjects = new StringBuilder("[");
        String human = "Truth for request " + truth.requestId().value() + " against dataset "
                + truth.datasetIdentity().datasetId() + ":" + truth.datasetIdentity().version() + "\n";
        for (int i = 0; i < truth.subjects().size(); i++) {
            SubjectTruth subject = truth.subjects().get(i);
            if (i > 0) subjects.append(',');
            subjects.append("{\"subjectId\":").append(quote(subject.subjectId().value()))
                    .append(",\"syntheticIdentityId\":").append(quote(subject.syntheticIdentityId().populationId()
                            + ":" + subject.syntheticIdentityId().ordinal()))
                    .append(",\"listed\":").append(subject.listed()).append(",\"sourceIdentities\":")
                    .append(sourceIdentities(subject.sourceIdentities())).append('}');
            human += "  " + subject.subjectId().value() + " -> " + subject.syntheticIdentityId() + " ("
                    + (subject.listed() ? subject.sourceIdentities() : "unlisted") + ")\n";
        }
        subjects.append(']');
        String data = "{\"requestId\":" + quote(truth.requestId().value()) + ",\"datasetId\":"
                + quote(truth.datasetIdentity().datasetId()) + ",\"datasetVersion\":" + quote(truth.datasetIdentity().version())
                + ",\"datasetContentFingerprint\":" + quote(truth.datasetContentFingerprint())
                + ",\"subjects\":" + subjects + "}";
        return Result.output(human.stripTrailing(), envelope("truth inspect", data, json), false);
    }

    private static Result simple(String command, String human, String data, boolean json) {
        return Result.output(human, envelope(command, data, json), false);
    }

    private static String envelope(String command, String data, boolean json) {
        return json ? "{\"format\":\"screeninglab-json-v1\",\"command\":" + quote(command)
                + ",\"data\":" + data + "}" : "";
    }

    private static String entityJson(int ordinal, ListedEntity entity) {
        return "{\"ordinal\":" + ordinal + ",\"sourceIdentity\":" + sourceIdentity(entity.identity())
                + ",\"names\":" + names(entity.names()) + ",\"designations\":["
                + entity.designations().stream().map(d -> "{\"programme\":" + quote(d.programme()) + ",\"value\":"
                        + quote(d.value()) + "}").collect(java.util.stream.Collectors.joining(",")) + "]}";
    }

    private static String requestJson(GeneratedRequest generated) {
        ScreeningRequest request = generated.request();
        StringBuilder subjects = new StringBuilder("[");
        for (int i = 0; i < request.subjects().size(); i++) {
            ScreeningSubject subject = request.subjects().get(i);
            if (i > 0) subjects.append(',');
            subjects.append("{\"id\":").append(quote(subject.id().value())).append(",\"type\":")
                    .append(quote(subject.type().name())).append(",\"role\":").append(quote(subject.role().value()))
                    .append(",\"names\":").append(names(subject.names())).append('}');
        }
        subjects.append(']');
        return "{\"ordinal\":" + generated.ordinal() + ",\"scenario\":" + quote(generated.scenario().name())
                + ",\"workloadConfigurationFingerprint\":" + quote(generated.workloadConfigurationFingerprint())
                + ",\"request\":{\"id\":" + quote(request.id().value()) + ",\"sourceReference\":"
                + quote(request.sourceReference().value()) + ",\"evaluatedAt\":" + quote(request.context().evaluatedAt().toString())
                + ",\"purpose\":" + quote(request.purpose().name()) + ",\"policy\":{\"id\":"
                + quote(request.policy().policyId()) + ",\"version\":" + quote(request.policy().version())
                + "},\"subjects\":" + subjects + "}}";
    }

    private static String requestHuman(GeneratedRequest generated) {
        ScreeningRequest request = generated.request();
        return "Request " + generated.ordinal() + " (" + generated.scenario() + ")\n"
                + "Id: " + request.id().value() + "; source: " + request.sourceReference().value()
                + "; evaluated: " + request.context().evaluatedAt() + "\n"
                + request.subjects().stream().map(s -> "  " + s.id().value() + " " + s.type() + "/" + s.role().value()
                        + ": " + s.names().stream().map(IdentityName::value).collect(java.util.stream.Collectors.joining("; ")))
                        .collect(java.util.stream.Collectors.joining("\n"));
    }

    private static String names(List<IdentityName> names) {
        return "[" + names.stream().map(n -> "{\"value\":" + quote(n.value()) + ",\"provenance\":{\"source\":"
                + quote(n.provenance().source()) + ",\"recordReference\":" + quote(n.provenance().recordReference())
                + ",\"attributeReference\":" + quote(n.provenance().attributeReference()) + "}}")
                .collect(java.util.stream.Collectors.joining(",")) + "]";
    }

    private static String sourceIdentities(List<SourceIdentity> identities) {
        return "[" + identities.stream().map(LaboratoryCommands::sourceIdentity)
                .collect(java.util.stream.Collectors.joining(",")) + "]";
    }

    private static String sourceIdentity(SourceIdentity identity) {
        return "{\"authority\":" + quote(identity.authority()) + ",\"source\":" + quote(identity.source())
                + ",\"recordId\":" + quote(identity.recordId()) + "}";
    }

    private static String strings(List<String> values) {
        return "[" + values.stream().map(LaboratoryCommands::quote)
                .collect(java.util.stream.Collectors.joining(",")) + "]";
    }

    private static String object(String name, String value) {
        return "{\"" + name + "\":" + quote(value) + "}";
    }

    private static String quote(String value) {
        StringBuilder escaped = new StringBuilder(value.length() + 2).append('"');
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            switch (c) {
                case '"' -> escaped.append("\\\"");
                case '\\' -> escaped.append("\\\\");
                case '\b' -> escaped.append("\\b");
                case '\f' -> escaped.append("\\f");
                case '\n' -> escaped.append("\\n");
                case '\r' -> escaped.append("\\r");
                case '\t' -> escaped.append("\\t");
                default -> {
                    if (c < 0x20) escaped.append(String.format("\\u%04x", (int)c));
                    else escaped.append(c);
                }
            }
        }
        return escaped.append('"').toString();
    }

    private static long parseLong(String text, String name) {
        try { return Long.parseLong(text); }
        catch (NumberFormatException exception) { throw new IllegalArgumentException("invalid " + name + ": " + text); }
    }

    private static int parseInt(String text, String name) {
        try { return Integer.parseInt(text); }
        catch (NumberFormatException exception) { throw new IllegalArgumentException("invalid " + name + ": " + text); }
    }

    private static void requireCount(List<String> args, int count, String usage) {
        if (args.size() != count) throw usage(usage);
    }

    private static IllegalArgumentException usage(String usage) {
        return new IllegalArgumentException("usage: " + usage);
    }

    public record Result(String human, String json, boolean quit, int exitCode) {
        public Result(String human, String json, boolean quit) { this(human, json, quit, 0); }
        public static Result output(String human, String json, boolean quit) {
            return new Result(human, json, quit, 0);
        }
        public static Result output(String human, String json, boolean quit, int exitCode) {
            return new Result(human, json, quit, exitCode);
        }
        public String rendered(boolean asJson) { return asJson ? json : human; }
    }
}
