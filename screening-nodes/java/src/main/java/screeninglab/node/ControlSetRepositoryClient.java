package screeninglab.node;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.LinkedHashMap;
import java.util.Map;

/** Bounded, no-redirect retrieval of the three named artifacts for one exact reference. */
public final class ControlSetRepositoryClient {
    private final NodeConfiguration configuration;
    private final HttpClient client;

    public ControlSetRepositoryClient(NodeConfiguration configuration) {
        this.configuration = configuration;
        client = HttpClient.newBuilder().connectTimeout(configuration.repositoryConnectTimeout())
                .followRedirects(HttpClient.Redirect.NEVER).build();
    }

    public Map<String, byte[]> retrieve(ControlSetReference reference) {
        Map<String, byte[]> result = new LinkedHashMap<>();
        long total = 0;
        for (String file : new String[] {"manifest.json", "datasets.json", "policies.json"}) {
            int remaining = Math.toIntExact(configuration.maxArtifactTotalBytes() - total);
            byte[] bytes = retrieveOne(reference, file, Math.min(configuration.maxArtifactFileBytes(), remaining));
            total += bytes.length;
            result.put(file, bytes);
        }
        return Map.copyOf(result);
    }

    private byte[] retrieveOne(ControlSetReference reference, String file, int maximumBytes) {
        String query = "id=" + encode(reference.id()) + "&version=" + encode(reference.version()) + "&file=" + file;
        URI uri = URI.create(configuration.repositoryBaseUri().toString().replaceAll("/$", "")
                + "/v1/control-sets/artifact?" + query);
        HttpRequest request = HttpRequest.newBuilder(uri).timeout(configuration.repositoryRequestTimeout())
                .header("Accept", "application/octet-stream, application/json").GET().build();
        try {
            HttpResponse<InputStream> response = client.send(request, HttpResponse.BodyHandlers.ofInputStream());
            try (InputStream body = response.body()) {
                if (response.statusCode() == 404)
                    throw new NodeFailure(404, "control_set_not_found", "requested Control Set artifact was not found");
                if (response.statusCode() < 200 || response.statusCode() >= 300)
                    throw new NodeFailure(503, "repository_unavailable", "Control Set repository returned HTTP " + response.statusCode());
                return readBounded(body, maximumBytes);
            }
        } catch (NodeFailure failure) {
            throw failure;
        } catch (InterruptedException exception) {
            Thread.currentThread().interrupt();
            throw new NodeFailure(503, "repository_unavailable", "Control Set retrieval was interrupted");
        } catch (IOException | RuntimeException exception) {
            throw new NodeFailure(503, "repository_unavailable", "Control Set repository is unavailable");
        }
    }

    private static byte[] readBounded(InputStream input, int limit) throws IOException {
        ByteArrayOutputStream output = new ByteArrayOutputStream(Math.min(limit, 8192));
        byte[] buffer = new byte[8192];
        int read;
        while ((read = input.read(buffer)) != -1) {
            if (output.size() + read > limit)
                throw new NodeFailure(413, "request_too_large", "Control Set artifact exceeds per-file or aggregate byte limit");
            output.write(buffer, 0, read);
        }
        return output.toByteArray();
    }

    private static String encode(String value) {
        StringBuilder encoded = new StringBuilder();
        for (byte b : value.getBytes(StandardCharsets.UTF_8)) {
            int c = b & 0xff;
            if ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
                    || c == '-' || c == '.' || c == '_' || c == '~') encoded.append((char) c);
            else encoded.append('%').append("0123456789ABCDEF".charAt(c >>> 4)).append("0123456789ABCDEF".charAt(c & 15));
        }
        return encoded.toString();
    }
}
