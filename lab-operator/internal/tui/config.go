package tui

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	ManagerURL       string
	RepositoryURL    string
	ListDataURL      string
	PaymentDataURL   string
	NodeURL          string
	NodeID           string
	ResultsRoot      string
	HealthTimeout    time.Duration
	RequestTimeout   time.Duration
	OperationTimeout time.Duration
}

func ParseConfig(args []string, output *strings.Builder) (Config, error) {
	root, err := os.Getwd()
	if err != nil {
		return Config{}, err
	}
	manager := env("SCREENINGLAB_MANAGER_URL", "http://127.0.0.1:8082")
	repository := env("SCREENINGLAB_REPOSITORY_URL", "http://127.0.0.1:8081")
	listData := env("SCREENINGLAB_LIST_DATA_URL", "http://127.0.0.1:8083")
	paymentData := env("SCREENINGLAB_PAYMENT_DATA_URL", "http://127.0.0.1:8084")
	nodeURL := os.Getenv("SCREENINGLAB_NODE_URL")
	if nodeURL == "" {
		nodeURL = "http://127.0.0.1:8080"
	}
	fs := flag.NewFlagSet("lab-tui", flag.ContinueOnError)
	fs.SetOutput(output)
	fs.StringVar(&manager, "manager-url", manager, "Lab Instance Manager base URL")
	fs.StringVar(&repository, "repository-url", repository, "Control Set Repository base URL")
	fs.StringVar(&listData, "list-data-url", listData, "List Data Fabric base URL")
	fs.StringVar(&paymentData, "payment-data-url", paymentData, "Payment Data Fabric base URL")
	fs.StringVar(&nodeURL, "node-url", nodeURL, "selected Screening Node base URL")
	nodeID := os.Getenv("SCREENINGLAB_NODE_ID")
	fs.StringVar(&nodeID, "node-id", nodeID, "exact configured Screening Node ID for generated Jobs")
	results := filepath.Join(root, "lab-results")
	if value := os.Getenv("SCREENINGLAB_RESULTS_DIR"); value != "" {
		results = value
	}
	fs.StringVar(&results, "results", results, "Run result root (defaults to ./lab-results)")
	healthTimeout := fs.Duration("health-timeout", 1500*time.Millisecond, "per-service status request timeout")
	requestTimeout := fs.Duration("request-timeout", 10*time.Second, "ordinary read request timeout")
	operationTimeout := fs.Duration("operation-timeout", 20*time.Minute, "publication, materialization, and Run submission timeout")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() != 0 {
		return Config{}, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	for _, value := range []struct{ name, raw string }{
		{"manager", manager}, {"repository", repository}, {"list data", listData}, {"payment data", paymentData}, {"node", nodeURL},
	} {
		if value.raw != "" {
			parsed, err := url.Parse(value.raw)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
				return Config{}, fmt.Errorf("%s URL must be an absolute HTTP(S) URL without user information", value.name)
			}
		}
	}
	if *healthTimeout <= 0 || *requestTimeout <= 0 || *operationTimeout <= 0 {
		return Config{}, errors.New("timeouts must be greater than zero")
	}
	absolute, err := filepath.Abs(results)
	if err != nil {
		return Config{}, fmt.Errorf("resolve results root: %w", err)
	}
	return Config{ManagerURL: manager, RepositoryURL: repository, ListDataURL: listData, PaymentDataURL: paymentData, NodeURL: nodeURL, NodeID: nodeID, ResultsRoot: absolute, HealthTimeout: *healthTimeout, RequestTimeout: *requestTimeout, OperationTimeout: *operationTimeout}, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
