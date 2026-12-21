package screeninglab.lab.synthetic.population;

import java.util.Objects;

/** Laboratory-only identity key. This value must never be copied into canonical inputs. */
public record SyntheticIdentityId(String populationId, long ordinal) implements Comparable<SyntheticIdentityId> {
    public SyntheticIdentityId {
        Objects.requireNonNull(populationId, "populationId");
        if (populationId.isBlank()) {
            throw new IllegalArgumentException("populationId must not be blank");
        }
        if (ordinal < 0) {
            throw new IllegalArgumentException("ordinal must not be negative");
        }
    }

    @Override
    public int compareTo(SyntheticIdentityId other) {
        int populationOrder = populationId.compareTo(other.populationId);
        return populationOrder != 0 ? populationOrder : Long.compare(ordinal, other.ordinal);
    }
}
