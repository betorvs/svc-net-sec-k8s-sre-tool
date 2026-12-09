package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"

	"github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/isolator"
	v1 "k8s.io/api/networking/v1"
)

type Payload struct {
	A isolator.WorkloadRef `json:"a"`
	B isolator.WorkloadRef `json:"b"`
}

func (s *ServerWeb) listIsolator(w http.ResponseWriter, r *http.Request) {
	list, err := s.client.ListNetworkPolicies(r.Context(), isolator.LabelIsolationID)
	if err != nil {
		s.logger.Error("Error connecting to kubernetes", "error", err)
		http.Error(w, "error connecting to kubernetes "+err.Error(), http.StatusBadGateway)
		return
	}
	js, err := anyToJsonBytes(list)
	if err != nil {
		s.logger.Error("Error parsing into json format", "error", err)
		http.Error(w, "cannot write output: "+err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, err = w.Write(js)
	if err != nil {
		s.logger.Error("Error writing response", "error", err)
		http.Error(w, "cannot write JSON output: "+err.Error(), http.StatusBadGateway)
		return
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
	if obj.A.Namespace == "" || obj.B.Namespace == "" {
		s.logger.Error("payload not valid, empty namespace", "validator", validateWorkloadRef(obj.A.Selector, obj.B.Selector))
		http.Error(w, "payload not valid ", http.StatusBadRequest)
		return
	}

	if obj.A.Namespace == obj.B.Namespace && !validateWorkloadRef(obj.A.Selector, obj.B.Selector) {
		s.logger.Error("payload not valid", "validator", validateWorkloadRef(obj.A.Selector, obj.B.Selector))
		http.Error(w, "payload not valid ", http.StatusBadRequest)
		return
	}

	if s.checkForbiddenNamespaces([]string{obj.A.Namespace, obj.B.Namespace}) {
		http.Error(w, fmt.Sprintf("Namespace not allowed in the list: %s or %s", obj.A.Namespace, obj.B.Namespace), http.StatusForbidden)
		return
	}

	id := isolator.CanonicalID(obj.A, obj.B)
	s.logger.Debug("id generated", "id", id)
	if s.client.CheckIsolateID(r.Context(), isolator.LabelIsolationID, id) {
		js, err := writeIsolatorResponse(id, obj, nil)
		if err != nil {
			s.logger.Error("Error parsing into json format", "error", err)
			http.Error(w, "error parsing into json format", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, err = w.Write(js)
		if err != nil {
			s.logger.Error("Error writing response", "error", err)
			http.Error(w, "error writing response", http.StatusBadGateway)
			return
		}
		return
	}

	policies := isolator.BuildPairPolicies(id, obj.A, obj.B, s.podCIDR)
	err = s.client.CreateNetworkPolicies(r.Context(), policies)
	if err != nil {
		s.logger.Error("error creating network policies", "err", err)
		http.Error(w, "error creating networking policies", http.StatusBadRequest)
		return
	}
	s.logger.Debug("policy generated", "policies", policies)
	js, err := writeIsolatorResponse(id, obj, policies)
	if err != nil {
		s.logger.Error("Error parsing into json format", "error", err)
		http.Error(w, "error parsing into json format", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, err = w.Write(js)
	if err != nil {
		s.logger.Error("Error writing response", "error", err)
		http.Error(w, "error writing response", http.StatusBadGateway)
		return
	}
}

func (s *ServerWeb) deleteIsolator(w http.ResponseWriter, r *http.Request) {
	idString := r.PathValue("id")
	if idString == "" {
		http.Error(w, "id cannot be empty", http.StatusBadRequest)
		return
	}
	if !s.client.CheckIsolateID(r.Context(), isolator.LabelIsolationID, idString) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		return
	}
	err := s.client.DeleteNetworkPoliciesByID(r.Context(), isolator.LabelIsolationID, idString)
	if err != nil {
		http.Error(w, "cannot delete network policy by id "+err.Error(), http.StatusBadRequest)
		s.logger.Error("cannot delete network policy", "id", idString, "err", err)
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

func writeIsolatorResponse(id string, obj Payload, policies []*v1.NetworkPolicy) ([]byte, error) {
	type Policies struct {
		Namespace string `json:"namespace,omitempty"`
		Name      string `json:"name,omitempty"`
	}
	policiesByName := []Policies{}
	if len(policies) != 0 {
		for _, p := range policies {
			pol := Policies{
				Namespace: p.Namespace,
				Name:      p.Name,
			}
			policiesByName = append(policiesByName, pol)
		}
	}

	type msg struct {
		ID string `json:"id"`
		Payload
		Policies []Policies `json:"policies,omitempty"`
	}
	m := msg{ID: id,
		Payload:  obj,
		Policies: policiesByName,
	}
	js, err := anyToJsonBytes(m)
	if err != nil {
		return []byte{}, err
	}
	return js, nil
}
