package api

import "github.com/prometheus/client_golang/prometheus/promhttp"

func (s *ServerWeb) Load() {
	s.register("GET /healthz", s.healthz)
	s.register("GET /api/v1/isolations", s.listIsolator)
	s.register("POST /api/v1/isolations", s.createIsolator)
	s.register("DELETE /api/v1/isolations/{id}", s.deleteIsolator)
	s.register("POST /api/v1/hardening", s.hardener)
	s.register("POST /api/v1/hardening/undo", s.undoHardener)
	// metrics
	s.mux.Handle("/metrics", promhttp.Handler())
	s.logger.Info("registering", "pattern", "/metrics")
}
