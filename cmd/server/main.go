package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/api"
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
	// Forbidden Namespaces
	forbiddenNamespaces := []string{"kube-system", "kube-public", "kube-node-lease", "local-path-storage", "calico-system", "sre-tool"}
	// logger
	var appLogLevel = new(slog.LevelVar)
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: appLogLevel}))
	slog.SetDefault(logger)
	port := flag.Int("port", 8080, "Port to listen on")
	logLevel := flag.String("log-level", "info", "log level: info or debug")
	inCluster := flag.Bool("in-cluster", true, "Running inside Kubernetes cluster")
	podCIDR := flag.String("pod-cidr", "10.244.0.0/16", "Kubernetes Pod CIDR")
	excludedNamespaces := flag.String("exclude-namespaces", "", fmt.Sprintf("Add more namespaces to not allow any changes to this list: %v", forbiddenNamespaces))
	writeTimeout := flag.Int("write-timeout", 10, "write timeout for endpoints")
	flag.Parse()
	switch *logLevel {
	case LogLevelDebug:
		appLogLevel.Set(slog.LevelDebug)
	default:
		appLogLevel.Set(slog.LevelInfo)
	}
	if *excludedNamespaces != "" {
		parsedByComma := strings.Split(*excludedNamespaces, ",")
		for _, ns := range parsedByComma {
			forbiddenNamespaces = append(forbiddenNamespaces, strings.TrimSpace(ns))
		}
	}
	logger.Info("Starting up", "log-level", *logLevel, "version", Version, "inCluster", *inCluster, "forbidden_namespaces", forbiddenNamespaces)
	// context
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// metrics
	// Set up OpenTelemetry.
	otelShutdown, err := api.SetupOTelSDK()
	if err != nil {
		logger.Error("error starting otel SDK", "err", err)
		os.Exit(1)
	}
	// Handle shutdown properly so nothing leaks.
	defer func() {
		err = errors.Join(err, otelShutdown(context.Background()))
	}()
	// k8s client
	client, err := k8sclient.New(*inCluster, logger)
	if err != nil {
		logger.Error("error creating kubernetes client", "err", err)
		os.Exit(1)
	}
	// new api
	setForbidden := make(map[string]struct{}, len(forbiddenNamespaces))
	for _, f := range forbiddenNamespaces {
		setForbidden[f] = struct{}{}
	}
	srv := api.New(*port, *writeTimeout, *podCIDR, setForbidden, logger, &client)
	srv.Load()
	go func() {
		if err := srv.Server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("Failed to start svc-net-sec-k8s-sre-tool server", "error", err)
		}
	}()

	<-ctx.Done()
	logger.Info("Shutting down server...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Attempt graceful shutdown
	if err := srv.Server.Shutdown(shutdownCtx); err != nil {
		logger.Error("Server forced to shutdown", "error", err)
	}

	logger.Info("Server shutdown complete")
}
