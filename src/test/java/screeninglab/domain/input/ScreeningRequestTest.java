package screeninglab.domain.input;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import java.util.ArrayList;
import java.util.List;
import org.junit.jupiter.api.Test;
import screeninglab.domain.DomainFixtures;
import screeninglab.domain.identity.SubjectRole;
import screeninglab.domain.identity.SubjectType;

class ScreeningRequestTest {
    @Test
    void defensivelyCopiesSubjectsAndNamesAndAllowsEmptySubjectSet() {
        List<screeninglab.domain.identity.IdentityName> names = new ArrayList<>();
        names.add(DomainFixtures.SUBJECT_NAME);
        ScreeningSubject subject = new ScreeningSubject(
                DomainFixtures.SUBJECT_ID, SubjectType.ORGANISATION, new SubjectRole("debtor"), names);
        names.clear();
        assertEquals(1, subject.names().size());
        assertThrows(UnsupportedOperationException.class, () -> subject.names().clear());

        List<ScreeningSubject> subjects = new ArrayList<>(List.of(subject));
        ScreeningRequest request = new ScreeningRequest(
                new RequestId("request-1"), new SourceReference("source-1"),
                new EvaluationContext(java.time.Instant.EPOCH), ScreeningPurpose.EXECUTION,
                DomainFixtures.POLICY, subjects);
        subjects.clear();

        assertEquals(1, request.subjects().size());
        assertThrows(UnsupportedOperationException.class, () -> request.subjects().clear());
        assertEquals(request, new ScreeningRequest(
                request.id(), request.sourceReference(), request.context(), request.purpose(),
                request.policy(), request.subjects()));
        assertEquals(List.of(), new ScreeningRequest(
                request.id(), request.sourceReference(), request.context(), request.purpose(),
                request.policy(), List.of()).subjects());
    }

    @Test
    void requiresExplicitContextAndResolvedPolicy() {
        ScreeningRequest request = DomainFixtures.request();
        assertThrows(NullPointerException.class, () -> new ScreeningRequest(
                request.id(), request.sourceReference(), null, request.purpose(), request.policy(), request.subjects()));
        assertThrows(NullPointerException.class, () -> new ScreeningRequest(
                request.id(), request.sourceReference(), request.context(), request.purpose(), null, request.subjects()));
    }
}
