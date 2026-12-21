package screeninglab.screening.reference;

import static org.junit.jupiter.api.Assertions.*;

import java.util.EnumMap;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.Test;
import screeninglab.domain.identity.SubjectId;
import screeninglab.domain.input.PolicyReference;
import screeninglab.domain.input.ScreeningRequest;
import screeninglab.domain.outcome.EvaluationAttribution;
import screeninglab.domain.outcome.ExecutionStatus;
import screeninglab.domain.outcome.ScreeningDecision;
import screeninglab.domain.outcome.ScreeningOutcome;
import screeninglab.lab.session.LaboratorySession;
import screeninglab.lab.workload.GeneratedRequest;
import screeninglab.lab.workload.Scenario;

class SyntheticScenarioScreeningTest {
    @Test
    void exercisesAllScenariosWithBothPoliciesWithoutPassingTruthToTheEngine() {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        session.compileSnapshot();
        session.prepareWorkload();
        ReferenceScreeningEngine engine = session.prepareEngine();
        Map<Scenario, GeneratedRequest> examples = new EnumMap<>(Scenario.class);
        for (int ordinal = 0; ordinal < session.workload().size(); ordinal++) {
            GeneratedRequest generated = session.workload().requestAt(ordinal);
            examples.putIfAbsent(generated.scenario(), generated);
        }
        assertEquals(Scenario.values().length, examples.size());

        List<PolicyReference> policies = session.configuration().policies().stream()
                .map(p -> p.identity()).toList();
        Map<Scenario, Map<PolicyReference, ScreeningOutcome>> outcomes = new EnumMap<>(Scenario.class);
        for (Scenario scenario : Scenario.values()) {
            GeneratedRequest generated = examples.get(scenario);
            for (PolicyReference policy : policies) {
                ScreeningRequest input = withPolicy(generated.request(), policy);
                ScreeningOutcome outcome = engine.evaluate(input);
                assertEquals(ExecutionStatus.COMPLETED, outcome.status(), scenario + " / " + policy);
                assertInstanceOf(EvaluationAttribution.class, outcome.attribution());
                assertEquals(policy, ((EvaluationAttribution) outcome.attribution()).policy());
                outcomes.computeIfAbsent(scenario, ignored -> new java.util.HashMap<>()).put(policy, outcome);
            }
        }

        PolicyReference nfcPolicy = policies.stream().filter(p -> p.policyId().equals("synthetic-policy")).findFirst().orElseThrow();
        PolicyReference identityPolicy = policies.stream().filter(p -> p.policyId().equals("synthetic-policy-identity")).findFirst().orElseThrow();
        for (PolicyReference policy : policies) {
            assertDebtorHasFinding(outcomes.get(Scenario.EXACT_PRIMARY).get(policy), examples.get(Scenario.EXACT_PRIMARY));
            assertDebtorHasFinding(outcomes.get(Scenario.EXACT_ALIAS).get(policy), examples.get(Scenario.EXACT_ALIAS));
            assertDebtorHasFinding(outcomes.get(Scenario.IDENTICAL_NAME_COLLISION).get(policy),
                    examples.get(Scenario.IDENTICAL_NAME_COLLISION));
            assertDebtorHasFinding(outcomes.get(Scenario.CROSS_SOURCE_LISTING).get(policy),
                    examples.get(Scenario.CROSS_SOURCE_LISTING));
        }
        assertEquals(ScreeningDecision.MATCH, outcomes.get(Scenario.CASE_VARIATION).get(nfcPolicy).decision());

        GeneratedRequest collision = examples.get(Scenario.IDENTICAL_NAME_COLLISION);
        assertFalse(collision.truth().subjects().get(0).listed());
        ScreeningOutcome collisionOutcome = outcomes.get(Scenario.IDENTICAL_NAME_COLLISION).get(nfcPolicy);
        assertTrue(collisionOutcome.findings().stream().anyMatch(f -> f.subjectId().equals(collision.request().subjects().get(0).id())));

        GeneratedRequest crossSource = examples.get(Scenario.CROSS_SOURCE_LISTING);
        ScreeningOutcome crossSourceOutcome = outcomes.get(Scenario.CROSS_SOURCE_LISTING).get(nfcPolicy);
        long distinctSources = crossSourceOutcome.findings().stream()
                .filter(f -> f.subjectId().equals(crossSource.request().subjects().get(0).id()))
                .map(f -> f.listedEntity().source()).distinct().count();
        assertTrue(distinctSources >= 2);

        GeneratedRequest repeated = examples.get(Scenario.REPEATED_IDENTITY);
        SubjectId first = repeated.request().subjects().get(0).id();
        SubjectId second = repeated.request().subjects().get(1).id();
        assertNotEquals(first, second);
        assertEquals(repeated.request().subjects().get(0).names().get(0).value(),
                repeated.request().subjects().get(1).names().get(0).value());
        ScreeningOutcome repeatedOutcome = outcomes.get(Scenario.REPEATED_IDENTITY).get(nfcPolicy);
        assertTrue(repeatedOutcome.findings().stream().anyMatch(f -> f.subjectId().equals(first)));
        assertTrue(repeatedOutcome.findings().stream().anyMatch(f -> f.subjectId().equals(second)));

        GeneratedRequest multiple = examples.get(Scenario.MULTIPLE_LISTED_SUBJECTS);
        ScreeningOutcome multipleOutcome = outcomes.get(Scenario.MULTIPLE_LISTED_SUBJECTS).get(identityPolicy);
        assertTrue(multipleOutcome.findings().stream().map(f -> f.subjectId()).distinct().count() >= 2);
    }

    private static void assertDebtorHasFinding(ScreeningOutcome outcome, GeneratedRequest generated) {
        SubjectId debtor = generated.request().subjects().get(0).id();
        assertTrue(outcome.findings().stream().anyMatch(f -> f.subjectId().equals(debtor)),
                generated.scenario() + " should match the generated debtor's exact listed name");
    }

    private static ScreeningRequest withPolicy(ScreeningRequest request, PolicyReference policy) {
        return new ScreeningRequest(request.id(), request.sourceReference(), request.context(), request.purpose(),
                policy, request.subjects());
    }
}
