package screeninglab.domain.identity;

import java.util.Objects;

/** Identifies the source record and attribute from which an assertion came. */
public record AttributeProvenance(String source, String recordReference, String attributeReference) {
    public AttributeProvenance {
        source = requireText(source, "source");
        recordReference = requireText(recordReference, "recordReference");
        attributeReference = requireText(attributeReference, "attributeReference");
    }

    /** Validates an opaque identity value without changing its source representation. */
    public static String requireText(String value, String name) {
        Objects.requireNonNull(value, name);
        if (value.isBlank()) {
            throw new IllegalArgumentException(name + " must not be blank");
        }
        return value;
    }
}
