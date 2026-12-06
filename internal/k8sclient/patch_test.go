package k8sclient

import (
	"context"
	"log/slog"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestHardener_IdempotentNoOp(t *testing.T) {
	ctx := context.Background()

	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "gateway",
			Namespace: "tenant-a",
		},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"app": "gateway"},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{"app": "gateway"},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  "gateway",
							Image: "envoyproxy/envoy:v1.31.0",
						},
					},
				},
			},
		},
	}

	clientset := fake.NewSimpleClientset(deploy)
	logger := slog.New(slog.DiscardHandler)
	scanner := K8S{
		client: clientset,
		logger: logger,
	}

	// apply hardening in a Deployment in memory
	firstRes, err := scanner.ScanAndHarden(ctx, []string{"tenant-a"}, false)
	if err != nil {
		t.Fatalf("unknown error: %v", err)
	}
	if firstRes.Summary.Patched != 1 || firstRes.Results[0].Status != "patched" {
		t.Fatalf("at leat 1 resource should be patched, but: %+v", firstRes)
	}

	// Clean fake client
	clientset.ClearActions()

	// Deployment already with hardening
	secondRes, err := scanner.ScanAndHarden(ctx, []string{"tenant-a"}, false)
	if err != nil {
		t.Fatalf("unknown error: %v", err)
	}

	if secondRes.Summary.Inspected != 1 || secondRes.Summary.Unchanged != 1 || secondRes.Summary.Patched != 0 {
		t.Errorf("summary not expected: %+v", secondRes.Summary)
	}
	if len(secondRes.Results) != 1 {
		t.Fatalf("at least 1 result in Results, but %d", len(secondRes.Results))
	}
	if secondRes.Results[0].Status != "unchanged" {
		t.Errorf("status = %q; want %q", secondRes.Results[0].Status, "unchanged")
	}
	if len(secondRes.Results[0].Changes) != 0 {
		t.Errorf("expecting 0 changes , but: %v", secondRes.Results[0].Changes)
	}

	// check if no action happening outside fake interface
	for _, action := range clientset.Actions() {
		verb := action.GetVerb()
		if verb == "update" || verb == "patch" {
			t.Errorf("unexpected write action (%s) executed in %s", verb, action.GetResource().Resource)
		}
	}
}
