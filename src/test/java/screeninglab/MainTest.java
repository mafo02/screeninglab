package screeninglab;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;

import org.junit.jupiter.api.Test;

class MainTest {
    @Test
    void printsApplicationNameAndCurrentJavaRuntimeVersion() {
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        PrintStream originalOut = System.out;

        try (PrintStream capturedOut = new PrintStream(output, true, StandardCharsets.UTF_8)) {
            System.setOut(capturedOut);
            Main.main(new String[0]);
        } finally {
            System.setOut(originalOut);
        }

        String[] lines = output.toString(StandardCharsets.UTF_8).split("\\R");
        assertEquals("ScreeningLab", lines[0]);
        assertTrue(lines[1].startsWith("Java version: "));
        assertEquals("Java version: " + Runtime.version(), lines[1]);
    }
}
