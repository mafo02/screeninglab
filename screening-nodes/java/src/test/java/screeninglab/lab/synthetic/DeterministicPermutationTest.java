package screeninglab.lab.synthetic;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.HashSet;
import java.util.Set;
import org.junit.jupiter.api.Test;

class DeterministicPermutationTest {
    @Test
    void affineMappingIsABijectionForBoundaryAndRepresentativeSizes() {
        for (int size : new int[] {0, 1, 2, 3, 4, 17, 128, 1_000}) {
            DeterministicPermutation first = new DeterministicPermutation(size, 17, "v1", "fixture");
            DeterministicPermutation repeat = new DeterministicPermutation(size, 17, "v1", "fixture");
            Set<Integer> values = new HashSet<>();
            for (int ordinal = 0; ordinal < size; ordinal++) {
                int value = first.at(ordinal);
                assertEquals(value, repeat.at(ordinal));
                assertTrue(value >= 0 && value < size);
                assertTrue(values.add(value));
            }
            assertEquals(size, values.size());
            if (size == 0) {
                assertThrows(IndexOutOfBoundsException.class, () -> first.at(0));
            }
        }
        assertThrows(IllegalArgumentException.class,
                () -> new DeterministicPermutation(-1, 1, "v1", "invalid"));
    }
}
