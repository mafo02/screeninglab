package screeninglab.lab.execution;

import java.io.IOException;
import screeninglab.domain.outcome.ScreeningOutcome;

@FunctionalInterface
public interface OutcomeSink {
    void accept(long ordinal, ScreeningOutcome outcome) throws IOException;
}
