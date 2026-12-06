package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"

	"github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/isolator"
)

type Payload struct {
	A isolator.WorkloadRef `json:"a"`
	B isolator.WorkloadRef `json:"b"`
}

func (s *ServerWeb) listIsolator(w http.ResponseWriter, r *http.Request) {
	list, err := s.client.ListNetworkPolicies(s.ctx, isolator.LabelIsolationID)
	if err != nil {
		s.logger.Error("Error connecting to kubernetes", "error", err)
		return
	}
	js, err := anyToJsonBytes(list)
	if err != nil {
		s.logger.Error("Error parsing into json format", "error", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, err = w.Write(js)
	if err != nil {
		s.logger.Error("Error writing response", "error", err)
	}
}

func (s *ServerWeb) createIsolator(w http.ResponseWriter, r *http.Request) {
	var obj Payload
	err := json.NewDecoder(r.Body).Decode(&obj)
	if err != nil {
		s.logger.Error("error decoding request", "err", err)
		http.Error(w, "JSON invalid: "+err.Error(), http.StatusBadRequest)
		return
	}
	s.logger.Info("received", "obj", obj)
	if obj.A.Namespace == "" || obj.B.Namespace == "" || validateWorkloadRef(obj.A.Selector, obj.A.Selector) {
		s.logger.Error("payload not valid", "validator", validateWorkloadRef(obj.A.Selector, obj.A.Selector))
		http.Error(w, "payload not valid ", http.StatusBadRequest)
		return
	}

	if s.checkForbiddenNamespaces([]string{obj.A.Namespace, obj.B.Namespace}) {
		http.Error(w, fmt.Sprintf("Namespace not allowed in the list: %s or %s", obj.A.Namespace, obj.B.Namespace), http.StatusForbidden)
		return
	}

	id := isolator.CanonicalID(obj.A, obj.B)
	s.logger.Debug("id generated", "id", id)
	if s.client.CheckIsolateID(s.ctx, isolator.LabelIsolationID, id) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		return
	}

	policies := isolator.BuildPairPolicies(id, obj.A, obj.B, s.podCIDR)
	err = s.client.CreateNetworkPolicies(s.ctx, policies)
	if err != nil {
		s.logger.Error("error creating network policies", "err", err)
		http.Error(w, "error creating networking policies", http.StatusBadRequest)
		return
	}
	s.logger.Info("policy generated", "policies", policies)
	type Policies struct {
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	policiesByName := []Policies{}
	for _, p := range policies {
		pol := Policies{
			Namespace: p.Namespace,
			Name:      p.Name,
		}
		policiesByName = append(policiesByName, pol)
	}

	type msg struct {
		ID string `json:"id"`
		Payload
		Policies []Policies `json:"policies"`
	}
	m := msg{ID: id,
		Payload:  obj,
		Policies: policiesByName,
	}
	js, err := anyToJsonBytes(m)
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
	w.WriteHeader(http.StatusCreated)
}

func (s *ServerWeb) deleteIsolator(w http.ResponseWriter, r *http.Request) {
	idString := r.PathValue("id")
	if idString == "" {
		http.Error(w, "id cannot be empty", http.StatusBadRequest)
		return
	}
	if !s.client.CheckIsolateID(s.ctx, isolator.LabelIsolationID, idString) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	err := s.client.DeleteNetworkPoliciesByID(s.ctx, isolator.LabelIsolationID, idString)
	if err != nil {
		http.Error(w, "JSON invalid: "+err.Error(), http.StatusBadRequest)
		return
	}
	s.logger.Debug("network policies deleted", "id", idString)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNoContent)
}

func validateWorkloadRef(selectorA, selectorB map[string]string) bool {
	if len(selectorA) == 0 || len(selectorB) == 0 {
		return false
	}
	return !maps.Equal(selectorA, selectorB)
}
