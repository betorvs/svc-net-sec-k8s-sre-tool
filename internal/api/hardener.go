package api

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type HardenerPayload struct {
	Namespaces []string `json:"namespaces"`
	DryRun     bool     `json:"dryRun"`
}

func (s *ServerWeb) hardener(w http.ResponseWriter, r *http.Request) {
	var payload HardenerPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "JSON invalid: "+err.Error(), http.StatusBadRequest)
		return
	}

	if len(payload.Namespaces) == 0 {
		http.Error(w, "should have at least one namespace", http.StatusBadRequest)
		return
	}

	if s.checkForbiddenNamespaces(payload.Namespaces) {
		http.Error(w, fmt.Sprintf("Namespace not allowed in the list: %v", payload.Namespaces), http.StatusForbidden)
		return
	}

	result, err := s.client.ScanAndHarden(r.Context(), payload.Namespaces, payload.DryRun)
	if err != nil {
		http.Error(w, "error processing ScanAndHarden "+err.Error(), http.StatusInternalServerError)
		return
	}
	js, err := anyToJsonBytes(result)
	if err != nil {
		s.logger.Error("Error parsing into json format", "error", err)
		http.Error(w, "error parsing into json format", http.StatusBadGateway)
		return
	}
	_, err = w.Write(js)
	if err != nil {
		s.logger.Error("Error writing response", "error", err)
		http.Error(w, "error writing response", http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
}

func (s *ServerWeb) undoHardener(w http.ResponseWriter, r *http.Request) {
	var payload HardenerPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "JSON invalid: "+err.Error(), http.StatusBadRequest)
		return
	}

	if len(payload.Namespaces) == 0 {
		http.Error(w, "should have at least one namespace", http.StatusBadRequest)
		return
	}

	if s.checkForbiddenNamespaces(payload.Namespaces) {
		http.Error(w, fmt.Sprintf("Namespace not allowed in the list: %v", payload.Namespaces), http.StatusForbidden)
		return
	}

	result, err := s.client.ScanAndUndo(r.Context(), payload.Namespaces, payload.DryRun)
	if err != nil {
		http.Error(w, "error processing ScanAndUndo "+err.Error(), http.StatusInternalServerError)
		return
	}
	js, err := anyToJsonBytes(result)
	if err != nil {
		s.logger.Error("Error parsing into json format", "error", err)
		http.Error(w, "error parsing into json format", http.StatusBadGateway)
		return
	}
	_, err = w.Write(js)
	if err != nil {
		s.logger.Error("Error writing response", "error", err)
		http.Error(w, "error writing response", http.StatusBadGateway)
		return
	}

	w.Header().Set("Content-Type", "application/json")
}
