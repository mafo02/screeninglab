package screeninglab.domain.input;

import screeninglab.domain.identity.AttributeProvenance;

/** Caller-assigned identity for a screening request. */
public record RequestId(String value) {
    public RequestId {
        value = AttributeProvenance.requireText(value, "value");
    }
}
