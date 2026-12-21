package screeninglab.lab.synthetic.population;

import java.util.Objects;

/** Immutable dimensions controlling virtual population identities. */
public record PopulationConfiguration(
        String populationId,
        int peopleCount,
        int organisationCount,
        int aliasesPerIdentity,
        long seed,
        String generatorVersion) {
    public PopulationConfiguration {
        Objects.requireNonNull(populationId, "populationId");
        Objects.requireNonNull(generatorVersion, "generatorVersion");
        if (populationId.isBlank() || generatorVersion.isBlank()) {
            throw new IllegalArgumentException("populationId and generatorVersion must not be blank");
        }
        if (peopleCount < 0 || organisationCount < 0 || aliasesPerIdentity < 0) {
            throw new IllegalArgumentException("population counts and aliasesPerIdentity must not be negative");
        }
        Math.addExact(peopleCount, organisationCount);
    }
}
