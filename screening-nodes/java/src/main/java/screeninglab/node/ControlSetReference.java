package screeninglab.node;

import java.util.Objects;

/** Exact immutable Control Set identity, semantic fingerprint and manifest-byte identity. */
public record ControlSetReference(String id, String version, String semanticFingerprint, String manifestSha256) {
    public ControlSetReference {
        id = requireText(id, "Control Set ID");
        version = requireText(version, "Control Set version");
        semanticFingerprint = requireFingerprint(semanticFingerprint, "semantic fingerprint");
        manifestSha256 = requireFingerprint(manifestSha256, "manifest SHA-256");
    }

    public boolean sameIdentity(ControlSetReference other) {
        return other != null && id.equals(other.id) && version.equals(other.version);
    }

    public static String requireText(String value, String label) {
        Objects.requireNonNull(value, label);
        if (value.isBlank()) throw new IllegalArgumentException(label + " must not be blank");
        PortableText.requireScalars(value, label);
        return value;
    }

    private static String requireFingerprint(String value, String label) {
        Objects.requireNonNull(value, label);
        if (!value.matches("[0-9a-f]{64}")) throw new IllegalArgumentException(label + " must be 64 lowercase hexadecimal characters");
        return value;
    }

    public java.util.Map<String, Object> toJson() {
        return java.util.Map.of("id", id, "version", version,
                "semanticFingerprint", semanticFingerprint, "manifestSha256", manifestSha256);
    }

    private static final class PortableText {
        private static void requireScalars(String value, String label) {
            for (int i = 0; i < value.length(); i++) {
                char c = value.charAt(i);
                if (Character.isHighSurrogate(c)) {
                    if (i + 1 >= value.length() || !Character.isLowSurrogate(value.charAt(i + 1)))
                        throw new IllegalArgumentException(label + " contains invalid Unicode");
                    i++;
                } else if (Character.isLowSurrogate(c)) throw new IllegalArgumentException(label + " contains invalid Unicode");
            }
        }
    }
}
