package screeninglab.domain.sanctions;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import java.util.ArrayList;
import java.util.List;
import org.junit.jupiter.api.Test;
import screeninglab.domain.DomainFixtures;

class SanctionsDatasetTest {
    @Test
    void copiesRecordsAndKeepsIndependentSourceIdentities() {
        ListedEntity first = new ListedEntity(
                DomainFixtures.LISTED_ID, List.of(DomainFixtures.LISTED_NAME), List.of(new Designation("UN", "X")));
        ListedEntity second = new ListedEntity(
                new SourceIdentity("authority-b", "feed-b", "record-1"),
                List.of(DomainFixtures.LISTED_NAME), List.of());
        List<ListedEntity> records = new ArrayList<>(List.of(first, second));
        SanctionsDataset dataset = new SanctionsDataset(new DatasetIdentity("unified-view", "1"), records);
        records.clear();

        assertEquals(List.of(first, second), dataset.entities());
        assertEquals("authority-a", dataset.entities().getFirst().identity().authority());
        assertEquals("authority-b", dataset.entities().get(1).identity().authority());
        assertThrows(UnsupportedOperationException.class, () -> dataset.entities().clear());
        assertThrows(IllegalArgumentException.class, () -> new SanctionsDataset(
                dataset.identity(), List.of(first, first)));
    }
}
