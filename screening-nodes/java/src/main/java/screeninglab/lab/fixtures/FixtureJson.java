package screeninglab.lab.fixtures;

import com.fasterxml.jackson.core.JsonFactory;
import com.fasterxml.jackson.core.JsonGenerator;
import com.fasterxml.jackson.core.JsonParser;
import com.fasterxml.jackson.core.JsonToken;
import java.io.IOException;
import java.io.StringWriter;
import java.io.Writer;
import java.math.BigInteger;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/** Small JSON data codec for the fixture contract, backed by Jackson Core's streaming API. */
public final class FixtureJson {
    private static final JsonFactory FACTORY = JsonFactory.builder().build();
    private FixtureJson() { }

    public static Object parse(String json) throws IOException {
        try (JsonParser parser = FACTORY.createParser(json)) {
            JsonToken first = parser.nextToken();
            if (first == null) throw new IllegalArgumentException("empty JSON input");
            Object value = readValue(parser, first, "$", 0);
            if (parser.nextToken() != null) throw new IllegalArgumentException("trailing JSON content");
            return value;
        }
    }

    public static String write(Object value) throws IOException {
        StringWriter writer = new StringWriter();
        write(value, writer);
        return writer.toString();
    }

    public static String writePretty(Object value) throws IOException {
        StringWriter writer = new StringWriter();
        try (JsonGenerator generator = FACTORY.createGenerator(writer)) {
            generator.useDefaultPrettyPrinter();
            writeValue(generator, value);
        }
        return writer.toString();
    }

    public static void write(Object value, Writer writer) throws IOException {
        try (JsonGenerator generator = FACTORY.createGenerator(writer)) {
            writeValue(generator, value);
        }
    }

    private static Object readValue(JsonParser parser, JsonToken token, String path, int depth) throws IOException {
        if (depth > 256) throw new IllegalArgumentException(path + " exceeds maximum JSON nesting depth");
        return switch (token) {
            case START_OBJECT -> {
                Map<String, Object> object = new LinkedHashMap<>();
                while (parser.nextToken() != JsonToken.END_OBJECT) {
                    if (parser.currentToken() != JsonToken.FIELD_NAME)
                        throw new IllegalArgumentException(path + " expected an object field");
                    String field = parser.currentName();
                    requireScalars(field, path + " field name");
                    if (object.containsKey(field)) throw new IllegalArgumentException(path + " contains duplicate field " + field);
                    JsonToken next = parser.nextToken();
                    if (next == null) throw new IllegalArgumentException(path + "." + field + " has no value");
                    object.put(field, readValue(parser, next, path + "." + field, depth + 1));
                }
                yield object;
            }
            case START_ARRAY -> {
                List<Object> array = new ArrayList<>();
                while (parser.nextToken() != JsonToken.END_ARRAY) {
                    JsonToken next = parser.currentToken();
                    if (next == null) throw new IllegalArgumentException(path + " has an unterminated array");
                    array.add(readValue(parser, next, path + "[" + array.size() + "]", depth + 1));
                }
                yield java.util.Collections.unmodifiableList(array);
            }
            case VALUE_STRING -> {
                String value = parser.getText();
                requireScalars(value, path);
                yield value;
            }
            case VALUE_NUMBER_INT -> {
                BigInteger value = parser.getBigIntegerValue();
                if (value.compareTo(BigInteger.valueOf(Long.MIN_VALUE)) < 0
                        || value.compareTo(BigInteger.valueOf(Long.MAX_VALUE)) > 0)
                    throw new IllegalArgumentException(path + " integer exceeds signed 64-bit range; encode large integers as strings");
                yield value.longValueExact();
            }
            case VALUE_TRUE -> true;
            case VALUE_FALSE -> false;
            case VALUE_NULL -> null;
            case VALUE_NUMBER_FLOAT -> parser.getDecimalValue();
            default -> throw new IllegalArgumentException(path + " has an unsupported JSON token " + token);
        };
    }

    private static void writeValue(JsonGenerator generator, Object value) throws IOException {
        if (value == null) generator.writeNull();
        else if (value instanceof String text) {
            requireScalars(text, "portable JSON string");
            generator.writeString(text);
        } else if (value instanceof Integer number) generator.writeNumber(number);
        else if (value instanceof Long number) generator.writeNumber(number);
        else if (value instanceof Boolean bool) generator.writeBoolean(bool);
        else if (value instanceof java.math.BigDecimal decimal) generator.writeNumber(decimal);
        else if (value instanceof Map<?, ?> map) {
            generator.writeStartObject();
            for (Map.Entry<?, ?> entry : map.entrySet()) {
                if (!(entry.getKey() instanceof String key)) throw new IllegalArgumentException("JSON object key must be text");
                requireScalars(key, "portable JSON field name");
                generator.writeFieldName(key);
                writeValue(generator, entry.getValue());
            }
            generator.writeEndObject();
        } else if (value instanceof List<?> list) {
            generator.writeStartArray();
            for (Object element : list) writeValue(generator, element);
            generator.writeEndArray();
        } else throw new IllegalArgumentException("unsupported fixture JSON value type: " + value.getClass().getName());
    }

    static void requireScalars(String value, String path) {
        for (int i = 0; i < value.length(); i++) {
            char current = value.charAt(i);
            if (Character.isHighSurrogate(current)) {
                if (i + 1 >= value.length() || !Character.isLowSurrogate(value.charAt(i + 1)))
                    throw new IllegalArgumentException(path + " contains an unpaired high surrogate at UTF-16 index " + i);
                i++;
            } else if (Character.isLowSurrogate(current)) {
                throw new IllegalArgumentException(path + " contains an unpaired low surrogate at UTF-16 index " + i);
            }
        }
    }

    static Map<String, Object> object(Object value, String path, String... allowedFields) {
        if (!(value instanceof Map<?, ?> input)) throw new IllegalArgumentException(path + " must be an object");
        Map<String, Object> result = new LinkedHashMap<>();
        for (Map.Entry<?, ?> entry : input.entrySet()) {
            String key = (String) entry.getKey();
            boolean allowed = List.of(allowedFields).contains(key);
            if (!allowed) throw new IllegalArgumentException(path + " contains unsupported field " + key);
            result.put(key, entry.getValue());
        }
        return result;
    }

    static void required(Map<String, Object> object, String path, String... fields) {
        for (String field : fields) if (!object.containsKey(field))
            throw new IllegalArgumentException(path + " is missing required field " + field);
    }

    static String text(Object value, String path) {
        if (!(value instanceof String text)) throw new IllegalArgumentException(path + " must be a string");
        requireScalars(text, path);
        return text;
    }

    static String optionalText(Map<String, Object> object, String key, String path) {
        return object.get(key) == null ? null : text(object.get(key), path + "." + key);
    }

    static long integer(Object value, String path) {
        if (!(value instanceof Long number)) throw new IllegalArgumentException(path + " must be an exact JSON integer");
        return number;
    }

    static int int32(Object value, String path) {
        long number = integer(value, path);
        try { return Math.toIntExact(number); }
        catch (ArithmeticException exception) { throw new IllegalArgumentException(path + " exceeds 32-bit integer range", exception); }
    }

    static boolean bool(Object value, String path) {
        if (!(value instanceof Boolean bool)) throw new IllegalArgumentException(path + " must be a boolean");
        return bool;
    }

    @SuppressWarnings("unchecked")
    static List<Object> array(Object value, String path) {
        if (!(value instanceof List<?> list)) throw new IllegalArgumentException(path + " must be an array");
        return (List<Object>) list;
    }
}
