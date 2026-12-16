package screeninglab.domain.policy;

/** Matching behavior identifiers supported by a screening profile. */
public enum MatchingStrategy {
    EXACT_NAME("1");

    private final String version;
    MatchingStrategy(String version) { this.version = version; }
    public String version() { return version; }
}
