package screeninglab.lab.synthetic;

import screeninglab.fingerprint.FingerprintWriter;

/** Stateless, domain-separated SHA-256 counter derivation for random-access synthetic values. */
public final class DeterministicValues {
    public static final String ALGORITHM = "sha256-counter-v1";

    private DeterministicValues() {
    }

    public static long value(long seed, String generatorVersion, String namespace, long ordinal, long draw) {
        byte[] bytes = new FingerprintWriter()
                .putString(ALGORITHM)
                .putLong(seed)
                .putString(generatorVersion)
                .putString(namespace)
                .putLong(ordinal)
                .putLong(draw)
                .finishBytes();
        long value = 0;
        for (int index = 0; index < Long.BYTES; index++) {
            value = (value << 8) | (bytes[index] & 0xffL);
        }
        return value;
    }

    public static int index(long seed, String generatorVersion, String namespace, long ordinal,
                            long draw, int bound) {
        if (bound <= 0) {
            throw new IllegalArgumentException("bound must be positive");
        }
        return (int) Long.remainderUnsigned(value(seed, generatorVersion, namespace, ordinal, draw), bound);
    }
}
