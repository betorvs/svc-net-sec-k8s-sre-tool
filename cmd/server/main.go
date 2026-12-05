package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/k8sclient"
)

const (
	LogLevelInfo  = "info"
	LogLevelDebug = "debug"
)

var (
	Version = "dev"
)

func main() {
	// logger
	var appLogLevel = new(slog.LevelVar)
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: appLogLevel}))
	slog.SetDefault(logger)
	port := flag.Int("port", 8080, "Port to listen on")
	logLevel := flag.String("log-level", "info", "log level: info or debug")
	inCluster := flag.Bool("in-cluster", true, "Running inside Kubernetes cluster")
	flag.Parse()
	switch *logLevel {
	case LogLevelDebug:
		appLogLevel.Set(slog.LevelDebug)
	default:
		appLogLevel.Set(slog.LevelInfo)
	}
	logger.Info("Starting up", "log-level", *logLevel, "version", Version, "inCluster", *inCluster)
	// context
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// k8s client
	client := k8sclient.New(*inCluster, logger)
	// mux server
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write([]byte("OK\n"))
		if err != nil {
			logger.Error("Error writing response", "error", err)
		}
	})
	mux.HandleFunc("/api/v1/networkpolicies", func(w http.ResponseWriter, r *http.Request) {
		list, err := client.ListNetworkPolicies(ctx)
		if err != nil {
			logger.Error("Error connecting to kubernetes", "error", err)
			return
		}
		js, err := json.Marshal(list)
		if err != nil {
			logger.Error("Error parsing into json format", "error", err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, err = w.Write([]byte(js))
		if err != nil {
			logger.Error("Error writing response", "error", err)
		}
	})
	logger.Info("Starting svc-net-sec-k8s-sre-tool server", "port", *port)
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%v", *port),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("Failed to start svc-net-sec-k8s-sre-tool server", "error", err)
		}
	}()

	<-ctx.Done()
	logger.Info("Shutting down server...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Attempt graceful shutdown
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("Server forced to shutdown", "error", err)
	}

	logger.Info("Server shutdown complete")
}
