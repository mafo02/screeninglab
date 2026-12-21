package screeninglab.domain.input;

import screeninglab.domain.identity.AttributeProvenance;

/** Versioned reference to the policy resolved before a request enters the kernel. */
public record PolicyReference(String policyId, String version) {
    public PolicyReference {
        policyId = AttributeProvenance.requireText(policyId, "policyId");
        version = AttributeProvenance.requireText(version, "version");
    }
}
