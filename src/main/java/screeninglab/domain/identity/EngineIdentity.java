package screeninglab.domain.identity;

/** Stable identity and version of a screening engine implementation. */
public record EngineIdentity(String name, String version) {
    public EngineIdentity {
        name = AttributeProvenance.requireText(name, "name");
        version = AttributeProvenance.requireText(version, "version");
    }
}
