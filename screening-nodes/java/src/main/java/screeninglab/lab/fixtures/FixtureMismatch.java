package screeninglab.lab.fixtures;

public record FixtureMismatch(long ordinal, String fieldPath, String expectedValue, String actualValue,
        String expectedEngine, String actualEngine) { }
