package screeninglab.lab.synthetic.sanctions;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import screeninglab.domain.identity.AttributeProvenance;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.sanctions.Designation;
import screeninglab.domain.sanctions.ListedEntity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.lab.synthetic.DeterministicPermutation;
import screeninglab.lab.synthetic.DeterministicValues;
import screeninglab.lab.synthetic.FingerprintWriter;
import screeninglab.lab.synthetic.population.SyntheticIdentityId;
import screeninglab.lab.synthetic.population.SyntheticPopulation;

/** Materializes a bounded canonical dataset and its laboratory-only identity membership index. */
public final class SyntheticSanctionsGenerator {
    public static final String GENERATOR_VERSION = "sanctions-dataset-v1";

    public SyntheticSanctionsDataset generate(
            SyntheticDatasetConfiguration configuration,
            SyntheticPopulation population) {
        Objects.requireNonNull(configuration, "configuration");
        Objects.requireNonNull(population, "population");
        validateFeasibility(configuration, population);

        DeterministicPermutation identityOrder = new DeterministicPermutation(
                Math.toIntExact(population.size()), configuration.seed(), configuration.generatorVersion(),
                "dataset-identity-selection");
        int sharedCount = configuration.overlapCount();
        int sourceAOnly = configuration.sourceARecordCount() - sharedCount;
        int sourceBOnly = configuration.sourceBRecordCount() - sharedCount;

        List<SyntheticIdentityId> sourceAIds = new ArrayList<>(configuration.sourceARecordCount());
        List<SyntheticIdentityId> sourceBIds = new ArrayList<>(configuration.sourceBRecordCount());
        for (int index = 0; index < sharedCount; index++) {
            SyntheticIdentityId id = new SyntheticIdentityId(
                    population.configuration().populationId(), identityOrder.at(index));
            sourceAIds.add(id);
            sourceBIds.add(id);
        }
        int nextIdentityOrdinal = sharedCount;
        for (int index = 0; index < sourceAOnly; index++) {
            sourceAIds.add(new SyntheticIdentityId(population.configuration().populationId(),
                    identityOrder.at(nextIdentityOrdinal++)));
        }
        for (int index = 0; index < sourceBOnly; index++) {
            sourceBIds.add(new SyntheticIdentityId(population.configuration().populationId(),
                    identityOrder.at(nextIdentityOrdinal++)));
        }

        List<ListedEntity> entities = new ArrayList<>(configuration.recordCount());
        Map<SyntheticIdentityId, List<SourceIdentity>> membership = new HashMap<>();
        appendSource(configuration, population, configuration.sourceA(), sourceAIds, entities, membership);
        appendSource(configuration, population, configuration.sourceB(), sourceBIds, entities, membership);
        SanctionsDataset canonicalDataset = new SanctionsDataset(configuration.identity(), entities);
        String configurationFingerprint = configurationFingerprint(configuration, population);
        String contentFingerprint = contentFingerprint(canonicalDataset);
        return new SyntheticSanctionsDataset(configuration, canonicalDataset, membership, population,
                configurationFingerprint, contentFingerprint);
    }

    private static void validateFeasibility(SyntheticDatasetConfiguration configuration,
                                            SyntheticPopulation population) {
        if (configuration.distinctIdentityCount() > population.size()) {
            throw new IllegalArgumentException("source counts and overlap require more identities than population size");
        }
        if (configuration.aliasesPerRecord() > population.configuration().aliasesPerIdentity()) {
            throw new IllegalArgumentException("aliasesPerRecord exceeds population aliasesPerIdentity");
        }
        try {
            Math.multiplyExact(configuration.recordCount(), Math.addExact(configuration.aliasesPerRecord(), 1));
        } catch (ArithmeticException exception) {
            throw new IllegalArgumentException("searchable name entry count exceeds the supported int range", exception);
        }
        if (population.size() > Integer.MAX_VALUE) {
            throw new IllegalArgumentException("population exceeds the supported int-indexed selection range");
        }
    }

    private static void appendSource(
            SyntheticDatasetConfiguration configuration,
            SyntheticPopulation population,
            String source,
            List<SyntheticIdentityId> identityIds,
            List<ListedEntity> entities,
            Map<SyntheticIdentityId, List<SourceIdentity>> membership) {
        for (int recordOrdinal = 0; recordOrdinal < identityIds.size(); recordOrdinal++) {
            SyntheticIdentityId syntheticId = identityIds.get(recordOrdinal);
            String recordId = source + "-record-" + recordOrdinal;
            SourceIdentity sourceIdentity = new SourceIdentity(configuration.authority(), source, recordId);
            List<IdentityName> names = new ArrayList<>(configuration.aliasesPerRecord() + 1);
            names.add(sourceName(population.primaryNameAt(syntheticId.ordinal()), source, recordId, "primary"));
            for (int aliasIndex = 0; aliasIndex < configuration.aliasesPerRecord(); aliasIndex++) {
                names.add(sourceName(population.aliasAt(syntheticId.ordinal(), aliasIndex), source, recordId,
                        "alias-" + (aliasIndex + 1)));
            }
            ListedEntity entity = new ListedEntity(sourceIdentity, names,
                    List.of(new Designation("synthetic-program-v1", "synthetically-designated")));
            entities.add(entity);
            membership.computeIfAbsent(syntheticId, ignored -> new ArrayList<>()).add(sourceIdentity);
        }
    }

    private static IdentityName sourceName(String value, String source, String recordId, String attribute) {
        return new IdentityName(value, new AttributeProvenance(source, recordId, attribute));
    }

    private static String configurationFingerprint(
            SyntheticDatasetConfiguration configuration, SyntheticPopulation population) {
        return new FingerprintWriter()
                .putString("screeninglab-synthetic-dataset-config-v1")
                .putString(configuration.identity().datasetId())
                .putString(configuration.identity().version())
                .putString(configuration.authority())
                .putString(configuration.sourceA())
                .putString(configuration.sourceB())
                .putInt(configuration.sourceARecordCount())
                .putInt(configuration.sourceBRecordCount())
                .putInt(configuration.aliasesPerRecord())
                .putInt(configuration.overlapCount())
                .putLong(configuration.seed())
                .putString(configuration.generatorVersion())
                .putString(GENERATOR_VERSION)
                .putString(DeterministicValues.ALGORITHM)
                .putString(population.configurationFingerprint())
                .finishHex();
    }

    /** Logical dataset identity/version is intentionally excluded from canonical content. */
    public static String contentFingerprint(SanctionsDataset dataset) {
        FingerprintWriter writer = new FingerprintWriter()
                .putString("screeninglab-canonical-sanctions-content-v1")
                .putInt(dataset.entities().size());
        for (ListedEntity entity : dataset.entities()) {
            writer.putString(entity.identity().authority())
                    .putString(entity.identity().source())
                    .putString(entity.identity().recordId())
                    .putInt(entity.names().size());
            for (IdentityName name : entity.names()) {
                writer.putString(name.value())
                        .putString(name.provenance().source())
                        .putString(name.provenance().recordReference())
                        .putString(name.provenance().attributeReference());
            }
            writer.putInt(entity.designations().size());
            for (Designation designation : entity.designations()) {
                writer.putString(designation.programme()).putString(designation.value());
            }
        }
        return writer.finishHex();
    }
}
