package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"screeninglab/control-set-repository/internal/httpapi"
	"screeninglab/control-set-repository/internal/repository"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8081", "HTTP listen address")
	data := flag.String("data-dir", "data/control-set-repository", "filesystem repository directory")
	fabric := flag.String("list-data-url", "", "optional List Data Fabric base URL")
	flag.Parse()
	if *listen == "" || *data == "" {
		log.Fatal("listen address and data directory must be non-empty")
	}
	dataDirectory := *data
	if !filepath.IsAbs(dataDirectory) {
		dataDirectory = filepath.Join(".", dataDirectory)
	}
	repo, err := repository.Open(dataDirectory)
	if err != nil {
		log.Fatalf("cannot open repository data directory: %v", err)
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("cannot listen on %s: %v", *listen, err)
	}
	handler, err := httpapi.WithListData(repo, *fabric)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	log.Printf("control-set repository listening address=%s dataDirectory=%s requestBytes=%d artifactFileBytes=%d artifactTotalBytes=%d preparedNameLimit=%d", listener.Addr(), repo.DataDirectory(), httpapi.MaxRequestBytes, repository.ArtifactMaxBytes, repository.ArtifactTotalMaxBytes, 2_000_000)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("repository server failed: %v", err)
		}
	case <-ctx.Done():
		log.Printf("control-set repository shutdown starting")
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			log.Printf("control-set repository shutdown error: %v", err)
			_ = server.Close()
		}
		log.Printf("control-set repository shutdown complete")
	}
}
