package isolator

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"

	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	LabelManagedBy   = "app.kubernetes.io/managed-by"
	LabelIsolationID = "net-sec.sre.tool/isolation-id"
	ManagedByValue   = "net-sec.sre.tool"
)

type WorkloadRef struct {
	Namespace string            `json:"namespace"`
	Selector  map[string]string `json:"selector"`
}

// CanonicalID generates a deterministic ID regardless of argument order (A,B vs B,A).
func CanonicalID(a, b WorkloadRef) string {
	canon := func(w WorkloadRef) string {
		keys := make([]string, 0, len(w.Selector))
		for k := range w.Selector {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		pairs := make([]string, 0, len(keys))
		for _, k := range keys {
			pairs = append(pairs, fmt.Sprintf("%s=%s", k, w.Selector[k]))
		}
		return w.Namespace + ":" + strings.Join(pairs, ",")
	}

	s1, s2 := canon(a), canon(b)
	if s1 > s2 {
		s1, s2 = s2, s1
	}
	sum := sha256.Sum256([]byte(s1 + "|" + s2))
	return fmt.Sprintf("iso-%x", sum[:6])
}

// BuildPairPolicies returns two symmetric NetworkPolicies (one per workload).
func BuildPairPolicies(id string, a, b WorkloadRef, podCIDR string) []*networkingv1.NetworkPolicy {
	return []*networkingv1.NetworkPolicy{
		buildSinglePolicy(id, "a", a, b, podCIDR),
		buildSinglePolicy(id, "b", b, a, podCIDR),
	}
}

func buildSinglePolicy(id, suffix string, target, blocked WorkloadRef, podCIDR string) *networkingv1.NetworkPolicy {
	peers := allowedPeersExcept(blocked, podCIDR)

	return &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fmt.Sprintf("sre-isolate-%s-%s", id, suffix),
			Namespace: target.Namespace,
			Labels: map[string]string{
				LabelManagedBy:   ManagedByValue,
				LabelIsolationID: id,
			},
		},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{
				MatchLabels: target.Selector,
			},
			PolicyTypes: []networkingv1.PolicyType{
				networkingv1.PolicyTypeIngress,
				networkingv1.PolicyTypeEgress,
			},
			Ingress: []networkingv1.NetworkPolicyIngressRule{{From: peers}},
			Egress:  []networkingv1.NetworkPolicyEgressRule{{To: peers}},
		},
	}
}

// allowedPeersExcept constructs peers matching everything EXCEPT `blocked`.
func allowedPeersExcept(blocked WorkloadRef, podCIDR string) []networkingv1.NetworkPolicyPeer {
	peers := []networkingv1.NetworkPolicyPeer{
		// 1. Allow external (non-pod) traffic
		{
			IPBlock: &networkingv1.IPBlock{
				CIDR:   "0.0.0.0/0",
				Except: []string{podCIDR},
			},
		},
		// 2. Allow all pods in any namespace OTHER than blocked.Namespace
		//    (Covers CoreDNS in kube-system and all other tenants)
		{
			NamespaceSelector: &metav1.LabelSelector{
				MatchExpressions: []metav1.LabelSelectorRequirement{
					{
						Key:      "kubernetes.io/metadata.name",
						Operator: metav1.LabelSelectorOpNotIn,
						Values:   []string{blocked.Namespace},
					},
				},
			},
		},
	}

	// 3. Inside blocked.Namespace, allow pods that do NOT match blocked.Selector.
	//    By De Morgan's Law: NOT (k1=v1 AND k2=v2) == (k1 != v1) OR (k2 != v2).
	//    Each negated key gets its own NetworkPolicyPeer entry (OR semantics).
	keys := make([]string, 0, len(blocked.Selector))
	for k := range blocked.Selector {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		peers = append(peers, networkingv1.NetworkPolicyPeer{
			NamespaceSelector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"kubernetes.io/metadata.name": blocked.Namespace,
				},
			},
			PodSelector: &metav1.LabelSelector{
				MatchExpressions: []metav1.LabelSelectorRequirement{
					{
						Key:      k,
						Operator: metav1.LabelSelectorOpNotIn,
						Values:   []string{blocked.Selector[k]},
					},
				},
			},
		})
	}

	return peers
}
