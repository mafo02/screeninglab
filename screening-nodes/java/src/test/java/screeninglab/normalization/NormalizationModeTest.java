package screeninglab.normalization;

import static org.junit.jupiter.api.Assertions.*;
import java.util.Locale;
import org.junit.jupiter.api.Test;

class NormalizationModeTest {
    @Test void nfcRootIsStableAndDoesOnlyItsDocumentedTransformations() {
        Locale previous = Locale.getDefault();
        try {
            Locale.setDefault(Locale.forLanguageTag("tr-TR"));
            assertEquals("i", NormalizationMode.NFC_LOWER_ROOT.normalize("I"));
            assertEquals("é", NormalizationMode.NFC_LOWER_ROOT.normalize("E\u0301"));
            assertEquals("straße", NormalizationMode.NFC_LOWER_ROOT.normalize("STRAẞE"));
            assertNotEquals(NormalizationMode.NFC_LOWER_ROOT.normalize("Straße"),
                    NormalizationMode.NFC_LOWER_ROOT.normalize("STRASSE"));
            assertEquals(" a  b ", NormalizationMode.NFC_LOWER_ROOT.normalize(" A  B "));
            assertEquals("a-b", NormalizationMode.NFC_LOWER_ROOT.normalize("A-B"));
            assertNotEquals(NormalizationMode.NFC_LOWER_ROOT.normalize("cafe"),
                    NormalizationMode.NFC_LOWER_ROOT.normalize("café"));
            assertEquals("é", NormalizationMode.NFC_LOWER_ROOT.normalize("E\u0301"));
            assertEquals("new york", NormalizationMode.NFC_LOWER_ROOT.normalize("New York"));
            assertNotEquals(NormalizationMode.NFC_LOWER_ROOT.normalize("New York"),
                    NormalizationMode.NFC_LOWER_ROOT.normalize("York New"));
            assertEquals("I", NormalizationMode.IDENTITY.normalize("I"));
        } finally { Locale.setDefault(previous); }
    }
}
