package screeninglab.lab.synthetic;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.HexFormat;

/** Small, ordered SHA-256 encoder using length-prefixed UTF-8 strings and big-endian integers. */
public final class FingerprintWriter {
    private final MessageDigest digest;
    private final byte[] scratch = new byte[8];

    public FingerprintWriter() {
        try {
            digest = MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException exception) {
            throw new IllegalStateException("SHA-256 is required by the Java platform", exception);
        }
    }

    public FingerprintWriter putString(String value) {
        byte[] bytes = value.getBytes(StandardCharsets.UTF_8);
        putInt(bytes.length);
        digest.update(bytes);
        return this;
    }

    public FingerprintWriter putNullableString(String value) {
        if (value == null) {
            putInt(-1);
        } else {
            putString(value);
        }
        return this;
    }

    public FingerprintWriter putInt(int value) {
        scratch[0] = (byte) (value >>> 24);
        scratch[1] = (byte) (value >>> 16);
        scratch[2] = (byte) (value >>> 8);
        scratch[3] = (byte) value;
        digest.update(scratch, 0, 4);
        return this;
    }

    public FingerprintWriter putLong(long value) {
        for (int index = 7; index >= 0; index--) {
            scratch[index] = (byte) value;
            value >>>= 8;
        }
        digest.update(scratch);
        return this;
    }

    public FingerprintWriter putBoolean(boolean value) {
        digest.update((byte) (value ? 1 : 0));
        return this;
    }

    public byte[] finishBytes() {
        return digest.digest();
    }

    public String finishHex() {
        return HexFormat.of().formatHex(finishBytes());
    }
}
