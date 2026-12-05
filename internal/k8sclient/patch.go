package k8sclient

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/hardener"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type HardenerResult struct {
	DryRun  bool      `json:"dryRun"`
	Summary Summary   `json:"summary"`
	Results []Results `json:"results"`
}
type Summary struct {
	Inspected int `json:"inspected"`
	Patched   int `json:"patched"`
	Unchanged int `json:"unchanged"`
	Skipped   int `json:"skipped"`
}
type Results struct {
	Namespace string   `json:"namespace"`
	Kind      string   `json:"kind"`
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	Changes   []string `json:"changes,omitempty"`
	Reason    string   `json:"reason,omitempty"`
}

func (c K8S) ScanAndHarden(ctx context.Context, namespaces []string, dryRun bool) (HardenerResult, error) {
	defaults := hardener.DefaultResources()
	out := HardenerResult{
		DryRun:  dryRun,
		Results: make([]Results, 0),
	}

	for _, ns := range namespaces {
		// 1. Deployments
		deps, err := c.client.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return out, fmt.Errorf("listing deployments %s: %w", ns, err)
		}
		for i := range deps.Items {
			d := &deps.Items[i]
			if err := c.processWorkload(ctx, ns, "Deployment", d.Name, d.Annotations, &d.Spec.Template.Spec, dryRun, defaults, &out); err != nil {
				return out, err
			}
		}

		// 2. StatefulSets
		stss, err := c.client.AppsV1().StatefulSets(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return out, fmt.Errorf("listing statefulsets %s: %w", ns, err)
		}
		for i := range stss.Items {
			sts := &stss.Items[i]
			if err := c.processWorkload(ctx, ns, "StatefulSet", sts.Name, sts.Annotations, &sts.Spec.Template.Spec, dryRun, defaults, &out); err != nil {
				return out, err
			}
		}

		// 3. DaemonSets
		dss, err := c.client.AppsV1().DaemonSets(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return out, fmt.Errorf("listing daemonsets %s: %w", ns, err)
		}
		for i := range dss.Items {
			ds := &dss.Items[i]
			if err := c.processWorkload(ctx, ns, "DaemonSet", ds.Name, ds.Annotations, &ds.Spec.Template.Spec, dryRun, defaults, &out); err != nil {
				return out, err
			}
		}

		// 4. Standalone Pods (without owner controller)
		pods, err := c.client.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return out, fmt.Errorf("listing pods %s: %w", ns, err)
		}
		for i := range pods.Items {
			p := &pods.Items[i]
			if len(p.OwnerReferences) == 0 {
				out.Summary.Inspected++
				out.Summary.Skipped++
				out.Results = append(out.Results, Results{
					Namespace: ns,
					Kind:      "Pod",
					Name:      p.Name,
					Status:    "skipped",
					Reason:    "standalone Pod without owner controller; skipping to avoid unrecoverable disruption",
				})
			}
		}
	}

	return out, nil
}

func (c K8S) processWorkload(
	ctx context.Context,
	ns, kind, name string,
	annotations map[string]string,
	podSpec *corev1.PodSpec,
	dryRun bool,
	defaults hardener.ResourceDefaults,
	out *HardenerResult,
) error {
	out.Summary.Inspected++

	// Takes an snapshot
	snapshotBytes, err := json.Marshal(podSpec)
	if err != nil {
		return fmt.Errorf("serializing snapshot of %s/%s: %w", kind, name, err)
	}

	changes := hardener.HardenPodSpec(podSpec, defaults)
	if len(changes) == 0 {
		out.Summary.Unchanged++
		out.Results = append(out.Results, Results{
			Namespace: ns,
			Kind:      kind,
			Name:      name,
			Status:    "unchanged",
		})
		return nil
	}

	if dryRun {
		out.Summary.Patched++
		out.Results = append(out.Results, Results{
			Namespace: ns,
			Kind:      kind,
			Name:      name,
			Status:    "would_patch",
			Changes:   changes,
		})
		return nil
	}

	if err := c.patchWorkload(ctx, ns, kind, name, annotations, snapshotBytes, podSpec); err != nil {
		return err
	}

	out.Summary.Patched++
	out.Results = append(out.Results, Results{
		Namespace: ns,
		Kind:      kind,
		Name:      name,
		Status:    "patched",
		Changes:   changes,
	})
	return nil
}

// patchWorkload uses StrategicMergePatch at PodTemplateSpec and annotation
func (c K8S) patchWorkload(
	ctx context.Context,
	ns, kind, name string,
	existingAnnotations map[string]string,
	snapshotBytes []byte,
	mutatedSpec *corev1.PodSpec,
) error {
	patchAnnotations := map[string]string{}
	// Keeps an original snapshot
	if existingAnnotations == nil || existingAnnotations[hardener.AnnotationSnapshot] == "" {
		patchAnnotations[hardener.AnnotationSnapshot] = string(snapshotBytes)
	}

	patchPayload := map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"spec": mutatedSpec,
			},
		},
	}
	if len(patchAnnotations) > 0 {
		patchPayload["metadata"] = map[string]any{
			"annotations": patchAnnotations,
		}
	}

	patchBytes, err := json.Marshal(patchPayload)
	if err != nil {
		return fmt.Errorf("gerando payload de patch para %s/%s: %w", kind, name, err)
	}

	opts := metav1.PatchOptions{FieldManager: "net-sec.sre.tool"}

	switch kind {
	case "Deployment":
		_, err = c.client.AppsV1().Deployments(ns).Patch(ctx, name, types.StrategicMergePatchType, patchBytes, opts)
	case "StatefulSet":
		_, err = c.client.AppsV1().StatefulSets(ns).Patch(ctx, name, types.StrategicMergePatchType, patchBytes, opts)
	case "DaemonSet":
		_, err = c.client.AppsV1().DaemonSets(ns).Patch(ctx, name, types.StrategicMergePatchType, patchBytes, opts)
	default:
		return fmt.Errorf("kind not supported for patch: %s", kind)
	}

	if err != nil {
		return fmt.Errorf("patching %s/%s at namespace %s: %w", kind, name, ns, err)
	}
	return nil
}
