import java.text.Normalizer;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Random;

/** Java 27 reference projections for the M2.6 published-name repertoire. */
public class M26NormalizationVectors {
    private static String normalize(String value) {
        return Normalizer.normalize(Normalizer.normalize(value, Normalizer.Form.NFC)
                .toLowerCase(Locale.ROOT), Normalizer.Form.NFC);
    }
    private static boolean target(String value) {
        return !value.isEmpty() && value.codePoints().allMatch(c ->
                c >= 0x20 && c <= 0x7e || c >= 0xc0 && c <= 0xd6
                || c >= 0xd8 && c <= 0xf6 || c >= 0xf8 && c <= 0xff);
    }
    private static String hex(String value) {
        StringBuilder out = new StringBuilder();
        value.codePoints().forEach(c -> {
            if (!out.isEmpty()) out.append(',');
            out.append(Integer.toHexString(c).toUpperCase(Locale.ROOT));
        });
        return out.toString();
    }
    private static void write(String value) {
        String comparison = normalize(value);
        System.out.println(hex(value) + "\t" + (target(comparison) ? hex(comparison) : "-"));
    }
    public static void main(String[] args) {
        if (args.length != 1) throw new IllegalArgumentException("use scalars or sequences");
        if (args[0].equals("scalars")) {
            for (int c = 0; c <= 0x10ffff; c++) {
                if (c >= 0xd800 && c <= 0xdfff) continue;
                String value = new String(Character.toChars(c));
                if (target(normalize(value))) write(value);
            }
            return;
        }
        if (!args[0].equals("sequences")) throw new IllegalArgumentException("use scalars or sequences");
        List<String> cases = new ArrayList<>(List.of("e\u0301", "E\u0301LODIE", "\u212A", "\u212B", "\u039F\u03A3",
                "\u0391\u03A3\uD839\uDDEE\u0392", "\uD801\uDC00", "\u2003", "Straße", "STRASSE",
                "A" + "\u0301".repeat(130), "\u0130", "  A  ", "\u00C5", "A\u030A"));
        List<Integer> repertoire = new ArrayList<>();
        for (int c = 0x20; c <= 0xff; c++) {
            if (target(new String(Character.toChars(c)))) repertoire.add(c);
        }
        for (int first : repertoire) for (int second : repertoire)
            cases.add(new String(Character.toChars(first)) + new String(Character.toChars(second)));
        int[] accents = {0x300, 0x301, 0x302, 0x303, 0x308, 0x30a, 0x327};
        for (int base : repertoire) for (int accent : accents) {
            String b = new String(Character.toChars(base));
            String a = new String(Character.toChars(accent));
            cases.add(b + a);
            cases.add(a + b);
        }
        Random random = new Random(2606);
        int[] specials = {0x212a, 0x212b, 0x130, 0x3a3, 0x1e5ee, 0x10400, 0x10428, 0x2003, 0x1e9e, 0x17f, 0x34f};
        for (int n = 0; n < 2000; n++) {
            StringBuilder value = new StringBuilder();
            int length = 1 + random.nextInt(7);
            for (int i = 0; i < length; i++) {
                int choice = random.nextInt(4);
                int c = switch (choice) {
                    case 0 -> 0x20 + random.nextInt(0x5f);
                    case 1 -> 0xc0 + random.nextInt(0x40);
                    case 2 -> 0x300 + random.nextInt(0x70);
                    default -> specials[random.nextInt(specials.length)];
                };
                value.appendCodePoint(c);
            }
            if (n % 100 == 0) value.append("\u0301".repeat(130));
            cases.add(value.toString());
        }
        cases.forEach(M26NormalizationVectors::write);
    }
}
