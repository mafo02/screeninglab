package screeninglab.domain.sanctions;

import screeninglab.domain.identity.AttributeProvenance;

/** Full identity of a record within its publishing authority and source. */
public record SourceIdentity(String authority, String source, String recordId) {
    public SourceIdentity {
        authority = AttributeProvenance.requireText(authority, "authority");
        source = AttributeProvenance.requireText(source, "source");
        recordId = AttributeProvenance.requireText(recordId, "recordId");
    }
}
