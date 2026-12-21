package screeninglab.domain;

import java.time.Instant;
import java.util.List;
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
import screeninglab.domain.outcome.MatchingEvidence;
import screeninglab.domain.outcome.ScreeningFinding;
import screeninglab.domain.policy.MatchingStrategy;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.domain.snapshot.SnapshotIdentity;

public final class DomainFixtures {
    public static final AttributeProvenance SUBJECT_PROVENANCE =
            new AttributeProvenance("payment", "payment-1", "debtor.name");
    public static final AttributeProvenance LISTED_PROVENANCE =
            new AttributeProvenance("authority-a", "record-1", "primary-name");
    public static final IdentityName SUBJECT_NAME = new IdentityName("  Acme, Inc.  ", SUBJECT_PROVENANCE);
    public static final IdentityName LISTED_NAME = new IdentityName("Acme Inc", LISTED_PROVENANCE);
    public static final SubjectId SUBJECT_ID = new SubjectId("subject-1");
    public static final SourceIdentity LISTED_ID = new SourceIdentity("authority-a", "feed-a", "record-1");
    public static final PolicyReference POLICY = new PolicyReference("standard", "3");
    public static final SnapshotIdentity SNAPSHOT = new SnapshotIdentity("daily", "2026-12-15T00:00Z");
    public static final EngineIdentity ENGINE = new EngineIdentity("reference", "1");

    private DomainFixtures() {
    }

    public static ScreeningRequest request() {
        return new ScreeningRequest(
                new RequestId("request-1"),
                new SourceReference("transaction-1"),
                new EvaluationContext(Instant.parse("2026-12-15T12:00:00Z")),
                ScreeningPurpose.INITIATION,
                POLICY,
                List.of(new ScreeningSubject(
                        SUBJECT_ID,
                        SubjectType.ORGANISATION,
                        new SubjectRole("debtor"),
                        List.of(SUBJECT_NAME))));
    }

    public static EvaluationAttribution attribution() {
        return new EvaluationAttribution(request().id(), request().context(), POLICY, SNAPSHOT, ENGINE);
    }

    public static ScreeningFinding finding() {
        return new ScreeningFinding(
                SUBJECT_ID,
                LISTED_ID,
                List.of(new MatchingEvidence(SUBJECT_NAME, LISTED_NAME, MatchingStrategy.EXACT_NAME)));
    }
}
