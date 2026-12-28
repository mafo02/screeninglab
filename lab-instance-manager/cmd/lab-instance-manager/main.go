package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"screeninglab/lab-instance-manager/internal/httpapi"
	"screeninglab/lab-instance-manager/internal/lab"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8082", "Lab Management API bind address")
	repository := flag.String("repository-url", "http://127.0.0.1:8081", "Control Set Repository base URL")
	payment := flag.String("payment-data-url", "", "optional Payment Data Fabric base URL")
	node := flag.String("node-url", "http://127.0.0.1:8080", "configured Screening Node base URL")
	nodeID := flag.String("node-id", "java-reference-01", "configured Screening Node identity")
	jobs := flag.String("jobs", "jobs", "immutable Job definition directory")
	fixtures := flag.String("fixtures", "../docs/conformance", "configured fixture root")
	corpus := flag.String("corpus", "../benchmarks/fixtures/m1-baseline", "immutable M1 corpus root")
	reports := flag.String("benchmark-reports", "../benchmarks/results", "existing M1 native benchmark report root")
	results := flag.String("results", "data", "local Run result directory")
	operationTimeout := flag.Duration("operation-timeout", 5*time.Second, "bounded management operation timeout")
	executionTimeout := flag.Duration("execution-timeout", 2*time.Minute, "manager-owned Run execution timeout")
	requestTimeout := flag.Duration("request-timeout", 10*time.Second, "outbound service request timeout")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected positional arguments")
	}
	repositoryURL, err := url.Parse(*repository)
	if err != nil {
		log.Fatalf("invalid repository URL: %v", err)
	}
	nodeURL, err := url.Parse(*node)
	if err != nil {
		log.Fatalf("invalid node URL: %v", err)
	}
	var paymentURL *url.URL
	if *payment != "" {
		paymentURL, err = url.Parse(*payment)
		if err != nil {
			log.Fatalf("invalid payment data URL: %v", err)
		}
	}
	manager, err := lab.NewManager(lab.Config{ListenAddress: *listen, RepositoryURL: repositoryURL, NodeURL: nodeURL, PaymentURL: paymentURL,
		NodeID: *nodeID, JobDirectory: *jobs, FixtureRoot: *fixtures, CorpusRoot: *corpus, BenchmarkReportRoot: *reports, BenchmarkSuiteRoot: filepath.Join(filepath.Dir(*reports), "suites"), ResultDirectory: *results,
		OperationTimeout: *operationTimeout, ExecutionTimeout: *executionTimeout, RequestTimeout: *requestTimeout})
	if err != nil {
		log.Fatalf("manager configuration failed: %v", err)
	}
	server := &http.Server{Addr: *listen, Handler: httpapi.New(manager), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 3 * time.Minute, IdleTimeout: 30 * time.Second}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("cannot listen on %s: %v", *listen, err)
	}
	stopping := make(chan os.Signal, 1)
	signal.Notify(stopping, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stopping
		ctx, cancel := context.WithTimeout(context.Background(), *operationTimeout)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()
	log.Printf("lab instance manager listening address=%s nodeId=%s", listener.Addr(), *nodeID)
	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
