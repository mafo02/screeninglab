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
                    + "  truth inspect <ordinal>       Show separate identity ground truth\n"
                    + "  quit                           Leave the laboratory\n"
                    + "Ordinals are zero-based. Dataset and workload readiness is shown by 'status'.";
        }
        return switch (command) {
            case "status" -> "status: shows active population configuration and whether a dataset and workload are ready.";
            case "config" -> "config show; config set <key> <value>; config load <file>; config save <file> [--force]; config reset. Scenario counts determine workload request count. Files use schema-versioned UTF-8 properties.";
            case "population" -> "population inspect <ordinal>: generates one identity directly; valid range is 0 through population size minus one.";
            case "dataset" -> "dataset generate; dataset summary; dataset inspect <ordinal>. Generation replaces the active dataset and clears prepared workload state.";
            case "workload" -> "workload prepare; workload summary; workload inspect <ordinal>; workload fingerprint. Fingerprinting streams the full workload only when explicitly requested.";
            case "truth" -> "truth inspect <ordinal>: shows synthetic identity and source-record associations separately from canonical request inspection.";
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
                + ",\"preparedRequests\":" + (session.workloadReady() ? session.workload().size() : "null") + "}";
        String human = "Population: " + c.population().populationId() + " ("
                + (c.population().peopleCount() + (long)c.population().organisationCount()) + " identities)\n"
                + "Dataset configuration: " + c.dataset().identity().datasetId() + ":" + c.dataset().identity().version()
                + " (" + c.dataset().recordCount() + " source records); "
                + (session.datasetReady() ? "active" : "not generated") + "\n"
                + "Workload configuration: " + c.workload().workloadId() + " (" + c.workload().requestCount()
                + " requests, " + c.workload().profile() + "); "
                + (session.workloadReady() ? "prepared" : "not prepared");
        return Result.output(human, envelope("status", data, json), false);
    }

    private Result config(List<String> args, boolean json) throws IOException {
        if (args.isEmpty()) throw usage("config show|set|load|save|reset");
        String action = args.get(0).toLowerCase(java.util.Locale.ROOT);
        switch (action) {
            case "show" -> {
                requireCount(args.subList(1, args.size()), 0, "config show");
                Map<String, String> values = LaboratoryConfigFile.values(session.configuration());
                StringBuilder data = new StringBuilder("{\"schemaVersion\":\"1\",\"values\":{");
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

    public record Result(String human, String json, boolean quit) {
        public static Result output(String human, String json, boolean quit) {
            return new Result(human, json, quit);
        }
        public String rendered(boolean asJson) { return asJson ? json : human; }
    }
}
