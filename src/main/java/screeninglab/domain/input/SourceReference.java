package screeninglab.domain.input;

import screeninglab.domain.identity.AttributeProvenance;

/** Opaque reference to the source transaction or activity. */
public record SourceReference(String value) {
    public SourceReference {
        value = AttributeProvenance.requireText(value, "value");
    }
}
