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

	"screeninglab/list-data-fabric/internal/httpapi"
	"screeninglab/list-data-fabric/internal/store"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8083", "HTTP listen address")
	data := flag.String("data-dir", "data/list-data-fabric", "filesystem repository directory")
	flag.Parse()
	if *listen == "" || *data == "" {
		log.Fatal("listen address and data directory must be non-empty")
	}
	dataDirectory := *data
	if !filepath.IsAbs(dataDirectory) {
		dataDirectory = filepath.Join(".", dataDirectory)
	}
	repo, err := store.Open(dataDirectory)
	if err != nil {
		log.Fatalf("cannot open repository data directory: %v", err)
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("cannot listen on %s: %v", *listen, err)
	}
	server := &http.Server{Handler: httpapi.New(repo), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 120 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	log.Printf("list data fabric listening address=%s", listener.Addr())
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
		log.Printf("list data fabric shutdown starting")
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			log.Printf("list data fabric shutdown error: %v", err)
			_ = server.Close()
		}
		log.Printf("list data fabric shutdown complete")
	}
}
