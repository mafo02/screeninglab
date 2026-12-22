package screeninglab.node;

import java.util.concurrent.CountDownLatch;
import java.util.concurrent.atomic.AtomicBoolean;
import screeninglab.screening.reference.ReferenceScreeningEngine;

/** Process entry point for the standalone node mode in the existing executable JAR. */
public final class NodeMain {
    private NodeMain() { }

    public static void run(String[] arguments) {
        if (arguments.length == 1 && (arguments[0].equals("--help") || arguments[0].equals("-h"))) {
            System.out.println("Usage: java -jar screening-lab-0.1.0-SNAPSHOT.jar " + NodeConfiguration.usage());
            return;
        }
        NodeConfiguration configuration = NodeConfiguration.parse(arguments);
        ControlSetPreparer preparer = new ControlSetPreparer(new ControlSetRepositoryClient(configuration));
        ScreeningNodeRuntime runtime = new ScreeningNodeRuntime(preparer);
        ScreeningNodeServer server;
        try { server = new ScreeningNodeServer(configuration, runtime); }
        catch (java.io.IOException exception) { throw new IllegalStateException("cannot bind Screening Node HTTP server", exception); }
        System.out.printf("starting node id=%s bind=%s:%d repository=%s workers=%d queueCapacity=%d requestBytes=%d artifactFileBytes=%d artifactTotalBytes=%d repositoryConnectTimeoutMs=%d repositoryRequestTimeoutMs=%d preparedCapacity=1%n",
                configuration.nodeId(), configuration.host(), configuration.port(), configuration.repositoryBaseUri(),
                configuration.workers(), configuration.queueCapacity(), configuration.maxRequestBytes(),
                configuration.maxArtifactFileBytes(), configuration.maxArtifactTotalBytes(),
                configuration.repositoryConnectTimeout().toMillis(), configuration.repositoryRequestTimeout().toMillis());
        AtomicBoolean stopping = new AtomicBoolean();
        Runnable shutdown = () -> {
            if (stopping.compareAndSet(false, true)) {
                System.out.printf("node shutdown start id=%s%n", configuration.nodeId());
                server.close();
                System.out.printf("node shutdown complete id=%s%n", configuration.nodeId());
            }
        };
        Runtime.getRuntime().addShutdownHook(new Thread(shutdown, "screening-node-shutdown"));
        server.start();
        System.out.println("node listening id=" + configuration.nodeId() + " address=" + configuration.host() + ":" + server.port()
                + " engine=" + ReferenceScreeningEngine.IDENTITY.name() + ":" + ReferenceScreeningEngine.IDENTITY.version());
        try { new CountDownLatch(1).await(); }
        catch (InterruptedException exception) { Thread.currentThread().interrupt(); }
        finally { shutdown.run(); }
    }
}
