package k8sclient

import (
	"context"
	"fmt"

	v1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func (c K8S) ListNetworkPolicies(ctx context.Context, label string) ([]v1.NetworkPolicy, error) {
	labels := metav1.ListOptions{}
	if label != "" {
		labels.LabelSelector = label
	}
	netpol, err := c.client.NetworkingV1().NetworkPolicies("").List(ctx, labels)
	if err != nil {
		return []v1.NetworkPolicy{}, err
	}
	return netpol.Items, nil
}

func (c K8S) CheckIsolateID(ctx context.Context, label, id string) bool {
	labels := metav1.ListOptions{
		LabelSelector: fmt.Sprintf("%s=%s", label, id),
	}
	netpol, err := c.client.NetworkingV1().NetworkPolicies("").List(ctx, labels)
	if err != nil {
		return false
	}
	if len(netpol.Items) != 0 {
		return true
	}
	return false
}

func (c K8S) CreateNetworkPolicies(ctx context.Context, policies []*v1.NetworkPolicy) error {
	for _, p := range policies {
		_, err := c.client.NetworkingV1().NetworkPolicies(p.Namespace).Create(ctx, p, metav1.CreateOptions{})
		if err != nil {
			return err
		}
	}
	return nil
}

func (c K8S) DeleteNetworkPoliciesByID(ctx context.Context, label, id string) error {
	labels := metav1.ListOptions{
		LabelSelector: fmt.Sprintf("%s=%s", label, id),
	}
	netpol, err := c.client.NetworkingV1().NetworkPolicies("").List(ctx, labels)
	if err != nil {
		return err
	}
	if len(netpol.Items) != 0 {
		for _, v := range netpol.Items {
			if len(v.Labels) != 0 {
				err := c.client.NetworkingV1().NetworkPolicies(v.Namespace).Delete(ctx, v.Name, metav1.DeleteOptions{})
				if err != nil {
					return err
				}
			}
		}
	}
	return nil
}
