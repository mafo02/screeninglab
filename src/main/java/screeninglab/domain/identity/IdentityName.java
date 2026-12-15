package screeninglab.domain.identity;

import java.util.Objects;

/** A source assertion preserving its original name value and provenance. */
public record IdentityName(String value, AttributeProvenance provenance) {
    public IdentityName {
        Objects.requireNonNull(value, "value");
        if (value.isBlank()) {
            throw new IllegalArgumentException("value must not be blank");
        }
        Objects.requireNonNull(provenance, "provenance");
    }
}
