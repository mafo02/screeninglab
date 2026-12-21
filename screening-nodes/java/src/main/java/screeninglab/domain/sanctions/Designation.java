package screeninglab.domain.sanctions;

import screeninglab.domain.identity.AttributeProvenance;

/** Source-reported designation and associated programme. */
public record Designation(String programme, String value) {
    public Designation {
        programme = AttributeProvenance.requireText(programme, "programme");
        value = AttributeProvenance.requireText(value, "value");
    }
}
