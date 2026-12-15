package screeninglab.lab.synthetic.population;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.List;
import java.util.stream.IntStream;
import org.junit.jupiter.api.Test;
import screeninglab.lab.synthetic.GenerationFixtures;

class SyntheticPopulationTest {
    @Test
    void randomAccessIsStableAndAliasCountDoesNotChangePrimaryNames() {
        SyntheticPopulation withAliases = GenerationFixtures.population(3, 73);
        SyntheticPopulation withoutAliases = GenerationFixtures.population(0, 73);

        for (long ordinal = 0; ordinal < withAliases.size(); ordinal++) {
            SyntheticIdentity first = withAliases.identityAt(ordinal);
            SyntheticIdentity second = withAliases.identityAt(ordinal);
            assertEquals(first, second);
            assertEquals(first.primaryName(), withoutAliases.identityAt(ordinal).primaryName());
            assertEquals(3, first.aliases().size());
        }
        assertNotEquals(withAliases.configurationFingerprint(), withoutAliases.configurationFingerprint());
        assertThrows(IndexOutOfBoundsException.class, () -> withAliases.identityAt(-1));
        assertThrows(IndexOutOfBoundsException.class, () -> withAliases.identityAt(withAliases.size()));
    }

    @Test
    void vocabularyIsUtf8VersionedAndGenerationIsOrderIndependent() {
        NameVocabulary vocabulary = NameVocabulary.loadBundled();
        assertEquals("v1", vocabulary.version());
        assertTrue(vocabulary.givenNames().contains("Élodie"));
        assertTrue(vocabulary.familyNames().contains("Müller"));
        assertTrue(vocabulary.contentFingerprint().matches("[0-9a-f]{64}"));

        SyntheticPopulation population = GenerationFixtures.population();
        assertEquals("Zoë Haddad (pc)", population.identityAt(12).primaryName());
        assertEquals(List.of("Okafor, Élodie (pc alias 1)", "Lind, Zoë (pc alias 2)"),
                population.identityAt(12).aliases());
        List<SyntheticIdentity> sequential = IntStream.range(0, 60)
                .mapToObj(index -> population.identityAt(index)).toList();
        List<SyntheticIdentity> concurrent = IntStream.range(0, 60).parallel()
                .mapToObj(index -> population.identityAt(index)).toList();
        assertEquals(sequential, concurrent);
        assertEquals(population.identityAt(59), sequential.getLast());
        assertEquals(population.identityAt(17).aliases().get(1), population.aliasAt(17, 1));
        assertThrows(IndexOutOfBoundsException.class, () -> population.aliasAt(17, 2));
    }

    @Test
    void generatedPrimaryAndAliasValuesRetainOriginalUnicodeStrings() {
        NameVocabulary vocabulary = new NameVocabulary("fixture-v1", List.of("Zoë"), List.of("Dvořák"),
                List.of("Élan & Co."), null);
        SyntheticPopulation population = new SyntheticPopulation(new PopulationConfiguration(
                "unicode-population", 1, 1, 1, 3, SyntheticPopulation.GENERATOR_VERSION), vocabulary);

        assertTrue(population.identityAt(0).primaryName().contains("Zoë Dvořák"));
        assertTrue(population.identityAt(0).aliases().getFirst().contains("Dvořák, Zoë"));
        assertTrue(population.identityAt(1).primaryName().contains("Élan & Co."));
        assertTrue(population.identityAt(1).primaryName().contains("(o1)"));
    }

    @Test
    void populationCountOverflowFailsExplicitly() {
        assertThrows(ArithmeticException.class, () -> new PopulationConfiguration(
                "overflow", Integer.MAX_VALUE, 1, 0, 1, "v1"));
    }

    @Test
    void fixedRequestProfilesHaveTheAgreedShapesAndCanonicalRoles() {
        assertEquals(1, screeninglab.lab.workload.RequestProfile.MINIMAL.subjectCount());
        assertEquals(4, screeninglab.lab.workload.RequestProfile.TYPICAL.subjectCount());
        assertEquals(8, screeninglab.lab.workload.RequestProfile.COMPLEX.subjectCount());
        assertEquals(32, screeninglab.lab.workload.RequestProfile.STRESS.subjectCount());
        assertEquals("debtor", screeninglab.lab.workload.RequestProfile.TYPICAL.roleAt(0).value());
        assertEquals("creditor", screeninglab.lab.workload.RequestProfile.TYPICAL.roleAt(1).value());
        assertEquals(screeninglab.domain.identity.SubjectType.FINANCIAL_INSTITUTION,
                screeninglab.lab.workload.RequestProfile.TYPICAL.typeAt(2,
                        screeninglab.domain.identity.SubjectType.ORGANISATION));
    }
}
