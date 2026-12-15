package screeninglab.lab.synthetic.population;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.Objects;
import screeninglab.lab.synthetic.FingerprintWriter;

/** Immutable, versioned UTF-8 vocabulary used by the virtual population. */
public record NameVocabulary(
        String version,
        List<String> givenNames,
        List<String> familyNames,
        List<String> organisationNames,
        String contentFingerprint) {
    private static final String RESOURCE = "/screeninglab/lab/synthetic/vocabulary/v1.txt";

    public NameVocabulary {
        Objects.requireNonNull(version, "version");
        givenNames = immutableValues(givenNames, "givenNames");
        familyNames = immutableValues(familyNames, "familyNames");
        organisationNames = immutableValues(organisationNames, "organisationNames");
        if (version.isBlank() || givenNames.isEmpty() || familyNames.isEmpty() || organisationNames.isEmpty()) {
            throw new IllegalArgumentException("vocabulary version and all sections must be nonempty");
        }
        String expected = fingerprint(version, givenNames, familyNames, organisationNames);
        if (contentFingerprint == null) {
            contentFingerprint = expected;
        } else if (!contentFingerprint.equals(expected)) {
            throw new IllegalArgumentException("contentFingerprint does not match vocabulary content");
        }
    }

    public static NameVocabulary loadBundled() {
        try (InputStream stream = NameVocabulary.class.getResourceAsStream(RESOURCE)) {
            if (stream == null) {
                throw new IllegalStateException("missing bundled vocabulary " + RESOURCE);
            }
            List<String> given = new ArrayList<>();
            List<String> family = new ArrayList<>();
            List<String> organisations = new ArrayList<>();
            boolean versionSeen = false;
            try (BufferedReader reader = new BufferedReader(new InputStreamReader(stream, StandardCharsets.UTF_8))) {
                String line;
                while ((line = reader.readLine()) != null) {
                    if (line.isBlank() || line.startsWith("#")) {
                        continue;
                    }
                    String[] fields = line.split("\\t", 2);
                    if (fields.length != 2 || fields[1].isBlank()) {
                        throw new IllegalStateException("invalid vocabulary row");
                    }
                    switch (fields[0]) {
                        case "version" -> {
                            if (versionSeen || !fields[1].equals("v1")) {
                                throw new IllegalStateException("unsupported bundled vocabulary version");
                            }
                            versionSeen = true;
                        }
                        case "given" -> given.add(fields[1]);
                        case "family" -> family.add(fields[1]);
                        case "organisation" -> organisations.add(fields[1]);
                        default -> throw new IllegalStateException("unknown vocabulary section " + fields[0]);
                    }
                }
            }
            if (!versionSeen) {
                throw new IllegalStateException("bundled vocabulary has no version row");
            }
            return new NameVocabulary("v1", given, family, organisations, null);
        } catch (IOException exception) {
            throw new IllegalStateException("cannot read bundled vocabulary", exception);
        }
    }

    private static List<String> immutableValues(List<String> values, String field) {
        List<String> copy = List.copyOf(Objects.requireNonNull(values, field));
        for (String value : copy) {
            if (value.isBlank()) {
                throw new IllegalArgumentException(field + " contains a blank value");
            }
        }
        return copy;
    }

    private static String fingerprint(String version, List<String> given, List<String> family,
                                      List<String> organisations) {
        FingerprintWriter writer = new FingerprintWriter()
                .putString("screeninglab-vocabulary-v1")
                .putString(version);
        putValues(writer, given);
        putValues(writer, family);
        putValues(writer, organisations);
        return writer.finishHex();
    }

    private static void putValues(FingerprintWriter writer, List<String> values) {
        writer.putInt(values.size());
        values.forEach(writer::putString);
    }
}
