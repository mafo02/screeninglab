package screeninglab.lab.benchmark;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.time.format.DateTimeFormatter;
import java.util.HexFormat;
import java.util.HashSet;
import java.util.Set;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.outcome.EvaluationAttribution;
import screeninglab.domain.outcome.MatchingEvidence;
import screeninglab.domain.outcome.OutcomeAttribution;
import screeninglab.domain.outcome.ScreeningFinding;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.domain.outcome.UnavailableAttribution;
import screeninglab.prepared.CompiledSnapshot;

/** Streaming implementation of M1.6's language-independent semantic outcome digest. */
public final class SemanticOutcomeChecksum {
    public static final String ALGORITHM = "screeninglab-semantic-outcome-checksum-v1";

    private final MessageDigest digest;
    private final String snapshotFingerprint;
    private final Set<PolicyReference> knownPolicies;
    private final long expectedCases;
    private final byte[] lengthBuffer = new byte[Long.BYTES];
    private long seenCases;
    private boolean finished;

    public SemanticOutcomeChecksum(long expectedCases, CompiledSnapshot snapshot) {
        if (expectedCases < 0) throw new IllegalArgumentException("expectedCases must be nonnegative");
        if (snapshot == null) throw new NullPointerException("snapshot");
        this.expectedCases = expectedCases;
        this.snapshotFingerprint = snapshot.manifest().semanticFingerprint();
        this.knownPolicies = Set.copyOf(snapshot.policies().keySet());
        try {
            this.digest = MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException exception) {
            throw new IllegalStateException("SHA-256 is required by Java", exception);
        }
        digest.update(ALGORITHM.getBytes(StandardCharsets.US_ASCII));
        digest.update((byte) 0);
        count("pass.case_count", expectedCases);
    }

    public void accept(long ordinal, ScreeningRequest request, ScreeningOutcome outcome) {
        if (finished) throw new IllegalStateException("checksum is already finalized");
        if (request == null || outcome == null) throw new NullPointerException("request and outcome are required");
        if (ordinal < 0) throw new IllegalArgumentException("ordinal must be nonnegative");
        if (seenCases >= expectedCases) throw new IllegalStateException("more cases received than declared");
        count("case.ordinal", ordinal);
        text("outcome.status", outcome.status().name());
        text("outcome.decision", outcome.decision().name());
        OutcomeAttribution attribution = outcome.attribution();
        if (attribution instanceof EvaluationAttribution evaluation) {
            text("attribution.kind", "evaluation");
            text("attribution.request_id", evaluation.requestId().value());
            text("attribution.evaluated_at", DateTimeFormatter.ISO_INSTANT.format(evaluation.context().evaluatedAt()));
            text("attribution.policy.id", evaluation.policy().policyId());
            text("attribution.policy.version", evaluation.policy().version());
            text("attribution.snapshot.id", evaluation.snapshot().snapshotId());
            text("attribution.snapshot.version", evaluation.snapshot().version());
            text("attribution.snapshot.semantic_fingerprint", snapshotFingerprint);
        } else if (attribution instanceof UnavailableAttribution) {
            text("attribution.kind", "unavailable");
            text("attribution.rejection_category", rejectionCategory(request));
        } else {
            throw new IllegalArgumentException("unsupported outcome attribution type: " + attribution.getClass().getName());
        }
        count("findings.count", outcome.findings().size());
        for (ScreeningFinding finding : outcome.findings()) {
            text("finding.subject_id", finding.subjectId().value());
            text("finding.source_identity.authority", finding.listedEntity().authority());
            text("finding.source_identity.source", finding.listedEntity().source());
            text("finding.source_identity.record_id", finding.listedEntity().recordId());
            count("finding.evidence.count", finding.evidence().size());
            for (MatchingEvidence evidence : finding.evidence()) {
                name("evidence.subject_name", evidence.subjectName());
                name("evidence.listed_name", evidence.listedName());
                text("evidence.strategy.id", evidence.strategy().name());
                text("evidence.strategy.version", evidence.strategy().version());
            }
        }
        seenCases = Math.addExact(seenCases, 1);
    }

    public String finishHex() {
        if (finished) throw new IllegalStateException("checksum is already finalized");
        if (seenCases != expectedCases) throw new IllegalStateException(
                "checksum received " + seenCases + " cases; expected " + expectedCases);
        finished = true;
        return HexFormat.of().formatHex(digest.digest());
    }

    private String rejectionCategory(ScreeningRequest request) {
        if (!knownPolicies.contains(request.policy())) return "unknown-policy";
        Set<String> ids = new HashSet<>();
        for (var subject : request.subjects()) if (!ids.add(subject.id().value())) return "duplicate-subject-id";
        throw new IllegalArgumentException("unavailable attribution is not explained by an M1.4 admission rejection");
    }

    private void name(String prefix, IdentityName name) {
        text(prefix + ".value", name.value());
        text(prefix + ".provenance.source", name.provenance().source());
        text(prefix + ".provenance.record_reference", name.provenance().recordReference());
        text(prefix + ".provenance.attribute_reference", name.provenance().attributeReference());
    }

    private void text(String tag, String value) {
        byte[] tagBytes = tag.getBytes(StandardCharsets.US_ASCII);
        byte[] payload = value.getBytes(StandardCharsets.UTF_8);
        frame(tagBytes, payload);
    }

    private void count(String tag, long value) {
        if (value < 0) throw new IllegalArgumentException("checksum counts must be nonnegative");
        byte[] payload = new byte[Long.BYTES];
        for (int i = 0; i < Long.BYTES; i++) payload[i] = (byte) (value >>> (56 - i * 8));
        frame(tag.getBytes(StandardCharsets.US_ASCII), payload);
    }

    private void frame(byte[] tag, byte[] payload) {
        lengthBuffer[0] = (byte) (tag.length >>> 24);
        lengthBuffer[1] = (byte) (tag.length >>> 16);
        lengthBuffer[2] = (byte) (tag.length >>> 8);
        lengthBuffer[3] = (byte) tag.length;
        digest.update(lengthBuffer, 0, Integer.BYTES);
        digest.update(tag);
        long length = payload.length;
        for (int i = 0; i < Long.BYTES; i++) lengthBuffer[i] = (byte) (length >>> (56 - i * 8));
        digest.update(lengthBuffer);
        digest.update(payload);
    }
}
