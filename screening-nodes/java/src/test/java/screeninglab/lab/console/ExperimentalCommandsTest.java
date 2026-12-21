package screeninglab.lab.console;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertSame;

import java.nio.file.Path;
import java.util.List;
import org.junit.jupiter.api.Test;
import screeninglab.lab.session.LaboratorySession;

class ExperimentalCommandsTest {
    @Test
    void fixtureVerificationDoesNotMutatePreparedLaboratorySession() throws Exception {
        LaboratorySession session = new LaboratorySession();
        session.generateDataset();
        session.compileSnapshot();
        session.prepareWorkload();
        session.prepareEngine();
        Object dataset = session.dataset();
        Object workload = session.workload();
        Object snapshot = session.snapshot();
        Object engine = session.engine();
        var configuration = session.configuration();

        LaboratoryCommands.Result result = new LaboratoryCommands(session).execute(
                List.of("fixtures", "verify", Path.of("docs/conformance/handcrafted").toString()), true);

        assertEquals(0, result.exitCode());
        assertSame(dataset, session.dataset());
        assertSame(workload, session.workload());
        assertSame(snapshot, session.snapshot());
        assertSame(engine, session.engine());
        assertSame(configuration, session.configuration());
    }
}
