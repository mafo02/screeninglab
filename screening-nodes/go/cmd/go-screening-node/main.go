package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"screeninglab/go-screening-node/internal/node"
)

func main() {
	id := flag.String("node-id", "go-reference-01", "node identity")
	host := flag.String("host", "127.0.0.1", "bind host")
	port := flag.Int("port", 8080, "bind port")
	repository := flag.String("repository-url", "http://127.0.0.1:8081", "Control Set repository base URL")
	flag.Parse()
	if *id == "" || *port < 0 || *port > 65535 {
		log.Fatal("invalid node configuration")
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("%s:%d", *host, *port))
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Handler: node.New(*id, *repository).Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	log.Printf("node configuration id=%s preparedCapacity=1 activeOperations=4 requestBytes=1048576 subjects=256 artifactFileBytes=16777216 artifactTotalBytes=33554432 resultBytes=16777216 repositoryTimeout=10s", *id)
	log.Printf("node listening id=%s address=%s", *id, listener.Addr())
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Print(err)
		}
	}()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	<-signals
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown timed out: %v", err)
		_ = server.Close()
	}
	log.Print("node shutdown complete")
}
