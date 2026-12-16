package screeninglab.normalization;

import java.text.Normalizer;
import java.util.Locale;

/** Versioned comparison transformations. Original canonical values are never modified. */
public enum NormalizationMode {
    IDENTITY("1"), NFC_LOWER_ROOT("1");

    private final String version;

    NormalizationMode(String version) { this.version = version; }
    public String version() { return version; }
    public String identifier() { return name(); }

    public String normalize(String value) {
        java.util.Objects.requireNonNull(value, "value");
        return switch (this) {
            case IDENTITY -> value;
            case NFC_LOWER_ROOT -> Normalizer.normalize(
                    Normalizer.normalize(value, Normalizer.Form.NFC).toLowerCase(Locale.ROOT), Normalizer.Form.NFC);
        };
    }
}
