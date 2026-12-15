package screeninglab.lab.synthetic.sanctions;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.TreeMap;
import screeninglab.domain.identity.IdentityName;
import screeninglab.domain.sanctions.ListedEntity;
import screeninglab.domain.sanctions.SanctionsDataset;
import screeninglab.domain.sanctions.SourceIdentity;
import screeninglab.lab.synthetic.population.SyntheticIdentityId;
import screeninglab.lab.synthetic.population.SyntheticPopulation;

/** Canonical dataset plus laboratory-only identity membership and reproduction metadata. */
public final class SyntheticSanctionsDataset {
    private final SyntheticDatasetConfiguration configuration;
    private final SanctionsDataset canonicalDataset;
    private final Map<SyntheticIdentityId, List<SourceIdentity>> membership;
    private final Map<SourceIdentity, ListedEntity> entitiesBySourceIdentity;
    private final List<SyntheticIdentityId> listedIdentityIds;
    private final List<SyntheticIdentityId> crossSourceIdentityIds;
    private final int[] listedOrdinals;
    private final long populationSize;
    private final String populationId;
    private final int organisationStartOrdinal;
    private final long organisationCount;
    private final int firstListedOrganisationIndex;
    private final int lastListedOrganisationIndex;
    private final long unlistedOrganisationCount;
    private final String populationConfigurationFingerprint;
    private final String configurationFingerprint;
    private final String contentFingerprint;
    private final int searchableNameEntryCount;

    SyntheticSanctionsDataset(
            SyntheticDatasetConfiguration configuration,
            SanctionsDataset canonicalDataset,
            Map<SyntheticIdentityId, List<SourceIdentity>> membership,
            SyntheticPopulation population,
            String configurationFingerprint,
            String contentFingerprint) {
        this.configuration = Objects.requireNonNull(configuration, "configuration");
        this.canonicalDataset = Objects.requireNonNull(canonicalDataset, "canonicalDataset");
        TreeMap<SyntheticIdentityId, List<SourceIdentity>> orderedMembership = new TreeMap<>();
        membership.forEach((id, records) -> orderedMembership.put(id, List.copyOf(records)));
        this.membership = Collections.unmodifiableMap(orderedMembership);
        Map<SourceIdentity, ListedEntity> byIdentity = new HashMap<>();
        int nameCount = 0;
        for (ListedEntity entity : canonicalDataset.entities()) {
            byIdentity.put(entity.identity(), entity);
            nameCount = Math.addExact(nameCount, entity.names().size());
        }
        this.entitiesBySourceIdentity = Map.copyOf(byIdentity);
        this.listedIdentityIds = List.copyOf(orderedMembership.keySet());
        List<SyntheticIdentityId> crossSource = new ArrayList<>();
        for (Map.Entry<SyntheticIdentityId, List<SourceIdentity>> entry : orderedMembership.entrySet()) {
            if (entry.getValue().size() > 1) {
                crossSource.add(entry.getKey());
            }
        }
        this.crossSourceIdentityIds = List.copyOf(crossSource);
        this.listedOrdinals = orderedMembership.keySet().stream()
                .mapToInt(id -> Math.toIntExact(id.ordinal())).sorted().toArray();
        this.populationSize = population.size();
        this.populationId = population.configuration().populationId();
        this.populationConfigurationFingerprint = population.configurationFingerprint();
        this.organisationStartOrdinal = population.configuration().peopleCount();
        this.organisationCount = population.configuration().organisationCount();
        this.firstListedOrganisationIndex = lowerBound(listedOrdinals, organisationStartOrdinal);
        this.lastListedOrganisationIndex = lowerBound(listedOrdinals,
                (long) organisationStartOrdinal + organisationCount);
        this.unlistedOrganisationCount = organisationCount
                - (lastListedOrganisationIndex - firstListedOrganisationIndex);
        this.configurationFingerprint = Objects.requireNonNull(configurationFingerprint, "configurationFingerprint");
        this.contentFingerprint = Objects.requireNonNull(contentFingerprint, "contentFingerprint");
        this.searchableNameEntryCount = nameCount;
    }

    public SyntheticDatasetConfiguration configuration() { return configuration; }
    public SanctionsDataset canonicalDataset() { return canonicalDataset; }
    public Map<SyntheticIdentityId, List<SourceIdentity>> membership() { return membership; }
    public List<SyntheticIdentityId> listedIdentityIds() { return listedIdentityIds; }
    public List<SyntheticIdentityId> crossSourceIdentityIds() { return crossSourceIdentityIds; }
    public String configurationFingerprint() { return configurationFingerprint; }
    public String contentFingerprint() { return contentFingerprint; }
    public int distinctIdentityCount() { return membership.size(); }
    public int sourceRecordCount() { return canonicalDataset.entities().size(); }
    public int searchableNameEntryCount() { return searchableNameEntryCount; }
    public long populationSize() { return populationSize; }
    public String populationId() { return populationId; }
    public String populationConfigurationFingerprint() { return populationConfigurationFingerprint; }
    public long unlistedOrganisationCount() { return unlistedOrganisationCount; }

    public List<SourceIdentity> recordsFor(SyntheticIdentityId id) {
        return membership.getOrDefault(id, List.of());
    }

    public ListedEntity entity(SourceIdentity sourceIdentity) {
        ListedEntity entity = entitiesBySourceIdentity.get(sourceIdentity);
        if (entity == null) {
            throw new IllegalArgumentException("unknown source identity " + sourceIdentity);
        }
        return entity;
    }

    public ListedEntity firstEntityFor(SyntheticIdentityId id) {
        List<SourceIdentity> sourceIdentities = recordsFor(id);
        if (sourceIdentities.isEmpty()) {
            throw new IllegalArgumentException("identity is not listed: " + id);
        }
        return entity(sourceIdentities.getFirst());
    }

    public IdentityName searchableNameAt(int ordinal) {
        if (ordinal < 0 || ordinal >= searchableNameEntryCount) {
            throw new IndexOutOfBoundsException("searchable name ordinal out of range: " + ordinal);
        }
        int namesPerRecord = configuration.aliasesPerRecord() + 1;
        int entityIndex = ordinal / namesPerRecord;
        int nameIndex = ordinal % namesPerRecord;
        return canonicalDataset.entities().get(entityIndex).names().get(nameIndex);
    }

    public SyntheticIdentityId listedIdentityAt(int rank) {
        return listedIdentityIds.get(rank);
    }

    public SyntheticIdentityId crossSourceIdentityAt(int rank) {
        return crossSourceIdentityIds.get(rank);
    }

    /** Selects a zero-based rank from the population complement without materializing it. */
    public SyntheticIdentityId unlistedIdentityAt(long rank) {
        long unlistedCount = populationSize - listedOrdinals.length;
        if (rank < 0 || rank >= unlistedCount) {
            throw new IndexOutOfBoundsException("unlisted identity rank out of range: " + rank);
        }
        int low = 0;
        int high = listedOrdinals.length;
        while (low < high) {
            int middle = (low + high) >>> 1;
            long unlistedBeforeListed = (long) listedOrdinals[middle] - middle;
            if (unlistedBeforeListed > rank) {
                high = middle;
            } else {
                low = middle + 1;
            }
        }
        return new SyntheticIdentityId(populationId, Math.addExact(rank, low));
    }

    /** Selects an unlisted organisation by rank without materializing the population complement. */
    public SyntheticIdentityId unlistedOrganisationAt(long rank) {
        if (rank < 0 || rank >= unlistedOrganisationCount) {
            throw new IndexOutOfBoundsException("unlisted organisation rank out of range: " + rank);
        }
        int low = firstListedOrganisationIndex;
        int high = lastListedOrganisationIndex;
        while (low < high) {
            int middle = (low + high) >>> 1;
            long unlistedBeforeListed = (long) listedOrdinals[middle] - organisationStartOrdinal
                    - (middle - firstListedOrganisationIndex);
            if (unlistedBeforeListed > rank) {
                high = middle;
            } else {
                low = middle + 1;
            }
        }
        long ordinal = (long) organisationStartOrdinal + rank + (low - firstListedOrganisationIndex);
        return new SyntheticIdentityId(populationId, ordinal);
    }

    private static int lowerBound(int[] sorted, long value) {
        int low = 0;
        int high = sorted.length;
        while (low < high) {
            int middle = (low + high) >>> 1;
            if (sorted[middle] < value) {
                low = middle + 1;
            } else {
                high = middle;
            }
        }
        return low;
    }
}
