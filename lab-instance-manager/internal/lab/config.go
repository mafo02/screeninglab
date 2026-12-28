package lab

import (
	"errors"
	"net/url"
	"time"
)

const (
	JobSchemaVersion        = "screeninglab-lab-job-v1"
	RunSchemaVersion        = "screeninglab-lab-run-result-v1"
	RunSchemaVersionV2      = "screeninglab-lab-run-result-v2"
	RunSchemaVersionV3      = "screeninglab-lab-run-result-v3"
	JobSchemaVersionV2      = "screeninglab-lab-job-v2"
	JobSchemaVersionV3      = "screeninglab-lab-job-v3"
	FixtureCaseLimit        = 10000
	FixtureFileLimit        = 16 << 20
	RequestBodyLimit        = 1 << 20
	ResultBodyLimit         = 16 << 20
	ResultTerminalReserve   = 2 << 20
	ArtifactByteLimit       = 64 << 20
	RunArtifactLimit        = 128 << 20
	ThroughputCaptureLimit  = 64 << 20
	DiagnosticEvidenceLimit = 10
	RepetitionLimit         = 10
)

type Config struct {
	ListenAddress       string
	RepositoryURL       *url.URL
	PaymentURL          *url.URL
	NodeURL             *url.URL
	NodeID              string
	JobDirectory        string
	FixtureRoot         string
	CorpusRoot          string
	BenchmarkReportRoot string
	BenchmarkSuiteRoot  string
	ResultDirectory     string
	OperationTimeout    time.Duration
	ExecutionTimeout    time.Duration
	RequestTimeout      time.Duration
}

func (c Config) Validate() error {
	if c.ListenAddress == "" || c.RepositoryURL == nil || c.NodeURL == nil || c.NodeID == "" ||
		c.JobDirectory == "" || c.FixtureRoot == "" || c.ResultDirectory == "" {
		return errors.New("manager configuration has an empty required value")
	}
	endpoints := []*url.URL{c.RepositoryURL, c.NodeURL}
	if c.PaymentURL != nil {
		endpoints = append(endpoints, c.PaymentURL)
	}
	for _, endpoint := range endpoints {
		if endpoint.Scheme != "http" && endpoint.Scheme != "https" || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
			return errors.New("service endpoints must be absolute HTTP(S) base URLs without credentials, query, or fragment")
		}
	}
	if c.OperationTimeout <= 0 || c.ExecutionTimeout <= 0 || c.RequestTimeout <= 0 {
		return errors.New("manager timeouts must be positive")
	}
	return nil
}
