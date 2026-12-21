package screeninglab.domain.identity;

/** Canonical identity of a subject within a screening request. */
public record SubjectId(String value) {
    public SubjectId {
        value = AttributeProvenance.requireText(value, "value");
    }
}
