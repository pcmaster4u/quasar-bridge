package main

import (
	"flag"
	"log/slog"
	"net/http"
	"os"
	"time"

	"quasarbridge/internal/claim"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8091", "HTTP listen address")
	flag.Parse()
	service, err := claim.NewService(os.Getenv("QB_CLAIM_TOKEN"))
	if err != nil {
		slog.Error("QB_CLAIM_TOKEN is required and must be valid")
		os.Exit(1)
	}
	server := &http.Server{Addr: *listen, Handler: service, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	if err := server.ListenAndServe(); err != nil {
		slog.Error("claim server stopped")
		os.Exit(1)
	}
}
