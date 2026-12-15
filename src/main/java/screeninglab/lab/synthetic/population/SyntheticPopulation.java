package screeninglab.lab.synthetic.population;

import java.util.ArrayList;
import java.util.List;
import java.util.Objects;
import screeninglab.domain.identity.SubjectType;
import screeninglab.lab.synthetic.DeterministicValues;
import screeninglab.lab.synthetic.FingerprintWriter;

/** Deterministic random-access virtual population; identities are generated on demand. */
public final class SyntheticPopulation {
    public static final String GENERATOR_VERSION = "population-v1";

    private final PopulationConfiguration configuration;
    private final NameVocabulary vocabulary;
    private final long size;
    private final String configurationFingerprint;

    public SyntheticPopulation(PopulationConfiguration configuration, NameVocabulary vocabulary) {
        this.configuration = Objects.requireNonNull(configuration, "configuration");
        this.vocabulary = Objects.requireNonNull(vocabulary, "vocabulary");
        this.size = Math.addExact((long) configuration.peopleCount(), configuration.organisationCount());
        this.configurationFingerprint = new FingerprintWriter()
                .putString("screeninglab-population-config-v1")
                .putString(configuration.populationId())
                .putInt(configuration.peopleCount())
                .putInt(configuration.organisationCount())
                .putInt(configuration.aliasesPerIdentity())
                .putLong(configuration.seed())
                .putString(configuration.generatorVersion())
                .putString(DeterministicValues.ALGORITHM)
                .putString(vocabulary.version())
                .putString(vocabulary.contentFingerprint())
                .finishHex();
    }

    public PopulationConfiguration configuration() {
        return configuration;
    }

    public NameVocabulary vocabulary() {
        return vocabulary;
    }

    public long size() {
        return size;
    }

    public String configurationFingerprint() {
        return configurationFingerprint;
    }

    public SyntheticIdentity identityAt(long ordinal) {
        checkOrdinal(ordinal);
        SyntheticIdentityId id = new SyntheticIdentityId(configuration.populationId(), ordinal);
        SubjectType type = typeAt(ordinal);
        String primaryName = primaryNameAt(ordinal);
        List<String> aliases = new ArrayList<>(configuration.aliasesPerIdentity());
        for (int aliasIndex = 0; aliasIndex < configuration.aliasesPerIdentity(); aliasIndex++) {
            aliases.add(aliasAt(ordinal, aliasIndex));
        }
        return new SyntheticIdentity(id, type, primaryName, aliases);
    }

    public String aliasAt(long ordinal, int aliasIndex) {
        checkOrdinal(ordinal);
        if (aliasIndex < 0 || aliasIndex >= configuration.aliasesPerIdentity()) {
            throw new IndexOutOfBoundsException("alias index out of range: " + aliasIndex);
        }
        SubjectType type = typeAt(ordinal);
        String alias = type == SubjectType.PERSON
                ? pick(vocabulary.familyNames(), "person-alias-family", ordinal, aliasIndex)
                        + ", " + pick(vocabulary.givenNames(), "person-alias-given", ordinal, aliasIndex)
                : pick(vocabulary.organisationNames(), "organisation-alias", ordinal, aliasIndex) + " Group";
        return alias + " (" + suffix(type, ordinal) + " alias " + (aliasIndex + 1) + ")";
    }

    public SubjectType typeAt(long ordinal) {
        checkOrdinal(ordinal);
        return ordinal < configuration.peopleCount() ? SubjectType.PERSON : SubjectType.ORGANISATION;
    }

    public String primaryNameAt(long ordinal) {
        checkOrdinal(ordinal);
        boolean person = ordinal < configuration.peopleCount();
        String discriminator = person ? "p" : "o";
        String suffix = discriminator + Long.toString(ordinal, 36);
        String primary;
        if (person) {
            String given = pick(vocabulary.givenNames(), "person-primary-given", ordinal, 0);
            String family = pick(vocabulary.familyNames(), "person-primary-family", ordinal, 0);
            primary = given + " " + family + " (" + suffix + ")";
        } else {
            String organisation = pick(vocabulary.organisationNames(), "organisation-primary", ordinal, 0);
            primary = organisation + " (" + suffix + ")";
        }
        return primary;
    }

    private void checkOrdinal(long ordinal) {
        if (ordinal < 0 || ordinal >= size) {
            throw new IndexOutOfBoundsException("identity ordinal out of range: " + ordinal);
        }
    }

    private static String suffix(SubjectType type, long ordinal) {
        return (type == SubjectType.PERSON ? "p" : "o") + Long.toString(ordinal, 36);
    }

    private String pick(List<String> values, String namespace, long ordinal, long draw) {
        int index = DeterministicValues.index(configuration.seed(), configuration.generatorVersion(),
                namespace + "/" + configuration.populationId() + "/" + vocabulary.contentFingerprint(),
                ordinal, draw, values.size());
        return values.get(index);
    }
}
