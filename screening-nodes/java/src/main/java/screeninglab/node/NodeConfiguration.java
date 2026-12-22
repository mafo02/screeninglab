package screeninglab.node;

import java.net.URI;
import java.time.Duration;
import java.util.HashSet;
import java.util.Set;

/** Immutable process-lifetime configuration for the standalone node. */
public record NodeConfiguration(
        String nodeId,
        String host,
        int port,
        URI repositoryBaseUri,
        int workers,
        int queueCapacity,
        int maxRequestBytes,
        int maxArtifactFileBytes,
        int maxArtifactTotalBytes,
        Duration repositoryConnectTimeout,
        Duration repositoryRequestTimeout) {

    public static final int MAX_SUBJECTS_PER_REQUEST = 256;
    public static final int DEFAULT_QUEUE_CAPACITY = 64;
    public static final int DEFAULT_MAX_REQUEST_BYTES = 1_048_576;
    public static final int DEFAULT_MAX_ARTIFACT_FILE_BYTES = 16_777_216;
    public static final int DEFAULT_MAX_ARTIFACT_TOTAL_BYTES = 33_554_432;

    public NodeConfiguration {
        if (nodeId == null || nodeId.isBlank()) throw new IllegalArgumentException("node ID must not be blank");
        if (host == null || host.isBlank()) throw new IllegalArgumentException("bind host must not be blank");
        if (port < 0 || port > 65_535) throw new IllegalArgumentException("port must be between 0 and 65535");
        if (repositoryBaseUri == null || repositoryBaseUri.getHost() == null
                || !("http".equalsIgnoreCase(repositoryBaseUri.getScheme())
                        || "https".equalsIgnoreCase(repositoryBaseUri.getScheme()))
                || repositoryBaseUri.getUserInfo() != null || repositoryBaseUri.getQuery() != null
                || repositoryBaseUri.getFragment() != null)
            throw new IllegalArgumentException("repository URL must be an absolute HTTP(S) base URL without credentials, query or fragment");
        if (workers < 1 || workers > 256) throw new IllegalArgumentException("workers must be between 1 and 256");
        if (queueCapacity < 1 || queueCapacity > 65_536) throw new IllegalArgumentException("queue capacity must be between 1 and 65536");
        if (maxRequestBytes < 1) throw new IllegalArgumentException("maximum request bytes must be positive");
        if (maxArtifactFileBytes < 1 || maxArtifactTotalBytes < maxArtifactFileBytes)
            throw new IllegalArgumentException("artifact limits must be positive and aggregate limit must be at least the per-file limit");
        if (repositoryConnectTimeout == null || repositoryConnectTimeout.isZero() || repositoryConnectTimeout.isNegative())
            throw new IllegalArgumentException("repository connect timeout must be positive");
        if (repositoryRequestTimeout == null || repositoryRequestTimeout.isZero() || repositoryRequestTimeout.isNegative())
            throw new IllegalArgumentException("repository request timeout must be positive");
    }

    public static NodeConfiguration defaults() {
        return new NodeConfiguration("java-reference-01", "127.0.0.1", 8080,
                URI.create("http://127.0.0.1:8081"), 4, DEFAULT_QUEUE_CAPACITY,
                DEFAULT_MAX_REQUEST_BYTES, DEFAULT_MAX_ARTIFACT_FILE_BYTES,
                DEFAULT_MAX_ARTIFACT_TOTAL_BYTES, Duration.ofSeconds(2), Duration.ofSeconds(10));
    }

    public static NodeConfiguration parse(String[] arguments) {
        NodeConfiguration defaults = defaults();
        String nodeId = defaults.nodeId();
        String host = defaults.host();
        int port = defaults.port();
        URI repository = defaults.repositoryBaseUri();
        int workers = defaults.workers();
        int queue = defaults.queueCapacity();
        int requestBytes = defaults.maxRequestBytes();
        int artifactFileBytes = defaults.maxArtifactFileBytes();
        int artifactTotalBytes = defaults.maxArtifactTotalBytes();
        Duration connectTimeout = defaults.repositoryConnectTimeout();
        Duration requestTimeout = defaults.repositoryRequestTimeout();
        Set<String> used = new HashSet<>();
        for (int i = 0; i < arguments.length; i++) {
            String option = arguments[i];
            if (!used.add(option)) throw new IllegalArgumentException("option supplied more than once: " + option);
            if (i + 1 >= arguments.length) throw new IllegalArgumentException(option + " requires a value");
            String value = arguments[++i];
            try {
                switch (option) {
                    case "--node-id" -> nodeId = value;
                    case "--host" -> host = value;
                    case "--port" -> port = Integer.parseInt(value);
                    case "--repository-url" -> repository = URI.create(value);
                    case "--workers" -> workers = Integer.parseInt(value);
                    case "--queue-capacity" -> queue = Integer.parseInt(value);
                    case "--max-request-bytes" -> requestBytes = Integer.parseInt(value);
                    case "--max-artifact-file-bytes" -> artifactFileBytes = Integer.parseInt(value);
                    case "--max-artifact-total-bytes" -> artifactTotalBytes = Integer.parseInt(value);
                    case "--repository-connect-timeout-ms" -> connectTimeout = Duration.ofMillis(Long.parseLong(value));
                    case "--repository-request-timeout-ms" -> requestTimeout = Duration.ofMillis(Long.parseLong(value));
                    default -> throw new IllegalArgumentException("unknown node option: " + option);
                }
            } catch (NumberFormatException exception) {
                throw new IllegalArgumentException(option + " requires a valid number", exception);
            } catch (IllegalArgumentException exception) {
                if (exception.getMessage() != null && exception.getMessage().startsWith("unknown node option:")) throw exception;
                throw new IllegalArgumentException("invalid value for " + option, exception);
            }
        }
        return new NodeConfiguration(nodeId, host, port, repository, workers, queue, requestBytes,
                artifactFileBytes, artifactTotalBytes, connectTimeout, requestTimeout);
    }

    public static String usage() {
        return "node options: [--node-id ID] [--host HOST] [--port PORT] [--repository-url URL] "
                + "[--workers N] [--queue-capacity N] [--max-request-bytes N] "
                + "[--max-artifact-file-bytes N] [--max-artifact-total-bytes N] "
                + "[--repository-connect-timeout-ms N] [--repository-request-timeout-ms N]";
    }
}
