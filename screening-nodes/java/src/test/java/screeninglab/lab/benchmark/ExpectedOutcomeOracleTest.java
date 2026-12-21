package screeninglab.lab.benchmark;

import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.List;
import org.junit.jupiter.api.Test;
import screeninglab.lab.execution.ScreeningOutcomeComparator;
import screeninglab.lab.session.LaboratorySession;

class ExpectedOutcomeOracleTest {
    @Test
    void independentlyBuildsExpectedSemanticsForTheSyntheticScenarioMix() {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        var snapshot = session.compileSnapshot();
        var workload = session.prepareWorkload();
        var engine = session.prepareEngine();
        var oracle = new ExpectedOutcomeOracle(List.of(session.dataset().canonicalDataset()),
                session.configuration().policies(), snapshot.manifest().identity());

        for (long ordinal = 0; ordinal < workload.size(); ordinal++) {
            var generated = workload.requestAt(ordinal);
            var expected = oracle.evaluate(generated.request());
            var actual = engine.evaluate(generated.request());
            var comparison = ScreeningOutcomeComparator.compare(expected, actual);
            assertTrue(comparison.equivalent(), generated.scenario() + " at ordinal " + ordinal
                    + " differed at " + comparison.firstDifference());
        }
    }
}
