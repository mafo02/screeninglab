package screeninglab.lab.synthetic;

/** Bounded affine bijection over [0,size); multiplication is safe for int-sized domains. */
public final class DeterministicPermutation {
    private final int size;
    private final long multiplier;
    private final long offset;

    public DeterministicPermutation(int size, long seed, String generatorVersion, String namespace) {
        if (size < 0) {
            throw new IllegalArgumentException("size must not be negative");
        }
        this.size = size;
        if (size <= 1) {
            multiplier = 1;
            offset = 0;
            return;
        }
        offset = Long.remainderUnsigned(
                DeterministicValues.value(seed, generatorVersion, namespace + "/offset", 0, 0), size);
        long candidate = 1 + Long.remainderUnsigned(
                DeterministicValues.value(seed, generatorVersion, namespace + "/multiplier", 0, 0), size - 1L);
        long selected = size - 1L;
        int attempts = Math.min(size - 1, 128);
        for (int attempt = 0; attempt < attempts; attempt++) {
            boolean nontrivial = size <= 3 || (candidate != 1 && candidate != size - 1L);
            if (greatestCommonDivisor(candidate, size) == 1 && nontrivial) {
                selected = candidate;
                break;
            }
            candidate++;
            if (candidate == size) {
                candidate = 1;
            }
        }
        multiplier = selected;
    }

    public int size() {
        return size;
    }

    public int at(int ordinal) {
        if (ordinal < 0 || ordinal >= size) {
            throw new IndexOutOfBoundsException("permutation ordinal out of range: " + ordinal);
        }
        if (size <= 1) {
            return ordinal;
        }
        long value = Math.addExact(Math.multiplyExact(multiplier, ordinal), offset);
        return (int) (value % size);
    }

    private static long greatestCommonDivisor(long left, long right) {
        while (right != 0) {
            long remainder = left % right;
            left = right;
            right = remainder;
        }
        return left;
    }
}
