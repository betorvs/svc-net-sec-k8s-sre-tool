package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/k8sclient"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

type ServerWeb struct {
	Server             *http.Server
	client             *k8sclient.K8S
	ctx                context.Context
	excludedNamespaces map[string]struct{}
	logger             *slog.Logger
	mux                *http.ServeMux
	podCIDR            string
}

func New(port int, podCIDR string, ctx context.Context, exclude map[string]struct{}, logger *slog.Logger, client *k8sclient.K8S) *ServerWeb {
	mux := http.NewServeMux()
	log := slog.NewLogLogger(logger.Handler(), slog.LevelError)
	handler := otelhttp.NewHandler(mux, "/")
	server := &http.Server{
		Addr:              fmt.Sprintf(":%v", port),
		Handler:           handler,
		ErrorLog:          log,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
	}
	return &ServerWeb{
		Server:             server,
		client:             client,
		ctx:                ctx,
		excludedNamespaces: exclude,
		logger:             logger,
		mux:                mux,
		podCIDR:            podCIDR,
	}
}

func (s *ServerWeb) healthz(w http.ResponseWriter, r *http.Request) {
	js, err := anyToJsonBytes("OK")
	if err != nil {
		s.logger.Error("Error parsing into json format", "error", err)
		return
	}
	_, err = w.Write(js)
	if err != nil {
		s.logger.Error("Error writing response", "error", err)
		return
	}
}

func (s *ServerWeb) register(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	s.logger.Info("registering", "pattern", pattern)
	s.mux.HandleFunc(pattern, handler)
}

func (s *ServerWeb) checkForbiddenNamespaces(items []string) bool {
	for _, item := range items {
		if _, found := s.excludedNamespaces[item]; found {
			return true
		}
	}
	return false
}

func anyToJsonBytes(s any) ([]byte, error) {
	js, err := json.Marshal(s)
	if err != nil {
		return []byte{}, err
	}
	return js, nil
}
