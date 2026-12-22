package screeninglab.node;

import java.util.concurrent.CountDownLatch;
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
        Runtime.getRuntime().addShutdownHook(new Thread(server::close, "screening-node-shutdown"));
        server.start();
        System.out.println("Screening Node " + configuration.nodeId() + " listening on " + configuration.host() + ":" + server.port()
                + " engine=" + ReferenceScreeningEngine.IDENTITY.name() + ":" + ReferenceScreeningEngine.IDENTITY.version());
        try { new CountDownLatch(1).await(); }
        catch (InterruptedException exception) { Thread.currentThread().interrupt(); }
        finally { server.close(); }
    }
}
