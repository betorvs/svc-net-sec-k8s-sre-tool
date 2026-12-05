package hardener

import (
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func TestHardenPodSpec_ClampsHighRequest(t *testing.T) {
	spec := &corev1.PodSpec{
		Containers: []corev1.Container{
			{
				Name:  "memory-heavy",
				Image: "nginx:1.27",
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceMemory: resource.MustParse("2Gi"),
					},
				},
			},
		},
	}

	changes := HardenPodSpec(spec, DefaultResources())

	wantMem := resource.MustParse("2Gi")
	gotLimit, hasLimit := spec.Containers[0].Resources.Limits[corev1.ResourceMemory]
	if !hasLimit {
		t.Fatalf("esperava limits.memory definido, mas não foi encontrado")
	}
	if gotLimit.Cmp(wantMem) != 0 {
		t.Errorf("limits.memory = %s; want %s", gotLimit.String(), wantMem.String())
	}

	gotReq := spec.Containers[0].Resources.Requests[corev1.ResourceMemory]
	if gotReq.Cmp(wantMem) != 0 {
		t.Errorf("requests.memory foi alterado indevidamente para %s; want %s", gotReq.String(), wantMem.String())
	}

	wantDiff := "container[memory-heavy].resources.limits.memory: nil -> 2Gi"
	if !slices.Contains(changes, wantDiff) {
		t.Errorf("diff esperado %q não encontrado em changes: %v", wantDiff, changes)
	}
}
