package screeninglab.lab.synthetic;

import screeninglab.fingerprint.FingerprintWriter;

import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertEquals;

import org.junit.jupiter.api.Test;

class DeterministicValuesTest {
    @Test
    void counterDerivationHasAStableSha256ReproducibilityVector() {
        assertEquals("fe66a22d2721be07", Long.toUnsignedString(
                DeterministicValues.value(17, "gen-v1", "test/name", 42, 3), 16));
        assertNotEquals(DeterministicValues.value(17, "gen-v1", "test/name", 42, 3),
                DeterministicValues.value(17, "gen-v1", "test/other", 42, 3));
        assertThrows(IllegalArgumentException.class,
                () -> DeterministicValues.index(1, "v1", "namespace", 0, 0, 0));
    }

    @Test
    void fingerprintEncodingHasUnambiguousUtf8FieldBoundariesAndNullEncoding() {
        String adjacentFields = new FingerprintWriter().putString("ab").putString("c").finishHex();
        String differentlySplit = new FingerprintWriter().putString("a").putString("bc").finishHex();
        String explicitNull = new FingerprintWriter().putNullableString(null).finishHex();
        String emptyString = new FingerprintWriter().putNullableString("").finishHex();
        String unicode = new FingerprintWriter().putString("Élodie").finishHex();

        assertNotEquals(adjacentFields, differentlySplit);
        assertNotEquals(explicitNull, emptyString);
        assertNotEquals(unicode, new FingerprintWriter().putString("Elodie").finishHex());
    }
}
