package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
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
	sanitizedNamespaces := sanitize(payload.Namespaces)
	if len(sanitizedNamespaces) != len(payload.Namespaces) {
		http.Error(w, fmt.Sprintf("you have duplicated namespaces: %v", payload.Namespaces), http.StatusForbidden)
		return
	}

	result, err := s.client.ScanAndHarden(r.Context(), sanitizedNamespaces, payload.DryRun)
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
	w.Header().Set("Content-Type", "application/json")
	_, err = w.Write(js)
	if err != nil {
		s.logger.Error("Error writing response", "error", err)
		http.Error(w, "error writing response", http.StatusBadGateway)
		return
	}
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

	sanitizedNamespaces := sanitize(payload.Namespaces)
	if len(sanitizedNamespaces) != len(payload.Namespaces) {
		http.Error(w, fmt.Sprintf("you have duplicated namespaces: %v", payload.Namespaces), http.StatusForbidden)
		return
	}

	result, err := s.client.ScanAndUndo(r.Context(), sanitizedNamespaces, payload.DryRun)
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
	w.Header().Set("Content-Type", "application/json")
	_, err = w.Write(js)
	if err != nil {
		s.logger.Error("Error writing response", "error", err)
		http.Error(w, "error writing response", http.StatusBadGateway)
		return
	}
}

func sanitize(in []string) []string {
	out := slices.Clone(in) // do not change original slice
	slices.Sort(out)
	return slices.Compact(out)
}
