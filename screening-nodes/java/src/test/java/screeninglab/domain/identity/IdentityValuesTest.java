package screeninglab.domain.identity;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import org.junit.jupiter.api.Test;

class IdentityValuesTest {
    @Test
    void preservesOriginalNameAndProvidesStructuralEquality() {
        AttributeProvenance provenance = new AttributeProvenance("feed", "record", "name");
        IdentityName name = new IdentityName("  Élodie O'Neil  ", provenance);

        assertEquals("  Élodie O'Neil  ", name.value());
        assertEquals(name, new IdentityName("  Élodie O'Neil  ", provenance));
    }

    @Test
    void rejectsMissingOrBlankIdentityValues() {
        assertThrows(NullPointerException.class, () -> new SubjectRole(null));
        assertThrows(IllegalArgumentException.class, () -> new SubjectRole("  "));
        assertThrows(IllegalArgumentException.class,
                () -> new IdentityName("", new AttributeProvenance("feed", "record", "name")));
    }
}
