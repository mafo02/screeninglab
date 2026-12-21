package screeninglab.domain.identity;

/** The subject's relationship to the screened transaction or activity. */
public record SubjectRole(String value) {
    public SubjectRole {
        value = AttributeProvenance.requireText(value, "value");
    }
}
