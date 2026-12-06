package k8sclient

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/hardener"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
)

const patchFieldManager = "net-sec.sre.tool"

// ScanAndUndo searches Deployments, StatefulSets, and DaemonSets across the
// provided namespaces and reverts changes applied by patchWorkload using the
// pre-hardening snapshot stored in AnnotationSnapshot.
//
// Workloads that do not carry the snapshot annotation are never modified.
// When dryRun is true, it reports the planned restorations without mutating
// any cluster resources.
func (c K8S) ScanAndUndo(ctx context.Context, namespaces []string, dryRun bool) (HardenerResult, error) {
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
			if err := c.processUndoWorkload(ctx, ns, "Deployment", d.Name, d.Annotations, &d.Spec.Template.Spec, dryRun, &out); err != nil {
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
			if err := c.processUndoWorkload(ctx, ns, "StatefulSet", sts.Name, sts.Annotations, &sts.Spec.Template.Spec, dryRun, &out); err != nil {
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
			if err := c.processUndoWorkload(ctx, ns, "DaemonSet", ds.Name, ds.Annotations, &ds.Spec.Template.Spec, dryRun, &out); err != nil {
				return out, err
			}
		}
	}

	return out, nil
}

// processUndoWorkload inspects a single controller workload, skips it if it has
// no snapshot annotation, validates the snapshot, and either previews (dryRun)
// or applies the rollback.
func (c K8S) processUndoWorkload(
	ctx context.Context,
	ns, kind, name string,
	annotations map[string]string,
	podSpec *corev1.PodSpec,
	dryRun bool,
	out *HardenerResult,
) error {
	out.Summary.Inspected++

	// Safety guard: never touch a resource that lacks the snapshot annotation.
	snapshotSpec, hasAnnotation, err := parseSnapshot(annotations, podSpec)
	if err != nil {
		return fmt.Errorf("parsing snapshot for %s/%s in namespace %s: %w", kind, name, ns, err)
	}
	if !hasAnnotation {
		out.Summary.Skipped++
		out.Results = append(out.Results, Results{
			Namespace: ns,
			Kind:      kind,
			Name:      name,
			Status:    "skipped",
			Reason:    "pre-hardening snapshot annotation not found; workload untouched",
		})
		return nil
	}

	// Compute the field-level changes on a copy so dry-run stays side-effect free.
	changes := restorePodSpec(podSpec.DeepCopy(), snapshotSpec)
	changes = append(changes, fmt.Sprintf("metadata.annotations[%s]: removed", hardener.AnnotationSnapshot))

	if dryRun {
		out.Summary.Patched++
		out.Results = append(out.Results, Results{
			Namespace: ns,
			Kind:      kind,
			Name:      name,
			Status:    "would_restore",
			Changes:   changes,
		})
		return nil
	}

	if err := c.undoWorkload(ctx, ns, kind, name); err != nil {
		return err
	}

	out.Summary.Patched++
	out.Results = append(out.Results, Results{
		Namespace: ns,
		Kind:      kind,
		Name:      name,
		Status:    "restored",
		Changes:   changes,
	})
	return nil
}

// parseSnapshot extracts and validates the pre-hardening PodSpec JSON stored
// in hardener.AnnotationSnapshot. It returns (nil, false, nil) when the
// annotation is absent or empty so callers can safely skip untouched resources.
func parseSnapshot(annotations map[string]string, liveSpec *corev1.PodSpec) (*corev1.PodSpec, bool, error) {
	if annotations == nil {
		return nil, false, nil
	}
	raw, exists := annotations[hardener.AnnotationSnapshot]
	if !exists || raw == "" {
		return nil, false, nil
	}

	var snapshot corev1.PodSpec
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return nil, true, fmt.Errorf("invalid snapshot JSON: %w", err)
	}

	// Reject obviously truncated/empty snapshots so we never wipe container specs.
	if liveSpec != nil && len(liveSpec.Containers) > 0 && len(snapshot.Containers) == 0 {
		return nil, true, fmt.Errorf("snapshot contains no containers")
	}

	return &snapshot, true, nil
}

// restorePodSpec selectively restores only the fields mutated by HardenPodSpec
// (pod SecurityContext, and per-container SecurityContext and Resources).
// Restoring targeted fields rather than overwriting the entire PodSpec ensures
// legitimate post-hardening updates (such as image bumps or added sidecars)
// are preserved safely.
func restorePodSpec(target *corev1.PodSpec, snapshot *corev1.PodSpec) []string {
	var changes []string

	if !reflect.DeepEqual(target.SecurityContext, snapshot.SecurityContext) {
		target.SecurityContext = snapshot.SecurityContext.DeepCopy()
		changes = append(changes, "pod.securityContext: restored to pre-hardening snapshot")
	}

	changes = append(changes, restoreContainers(target.InitContainers, snapshot.InitContainers, "initContainer")...)
	changes = append(changes, restoreContainers(target.Containers, snapshot.Containers, "container")...)

	return changes
}

// restoreContainers matches containers by name between target and snapshot and
// restores their SecurityContext and Resources to the snapshot values.
func restoreContainers(target []corev1.Container, snapshot []corev1.Container, kind string) []string {
	var changes []string

	snapByName := make(map[string]corev1.Container, len(snapshot))
	for _, c := range snapshot {
		snapByName[c.Name] = c
	}

	for i := range target {
		snapC, ok := snapByName[target[i].Name]
		if !ok {
			// Container was added after the snapshot was taken; leave it untouched.
			continue
		}

		prefix := fmt.Sprintf("%s[%s]", kind, target[i].Name)
		if !reflect.DeepEqual(target[i].SecurityContext, snapC.SecurityContext) {
			target[i].SecurityContext = snapC.SecurityContext.DeepCopy()
			changes = append(changes, prefix+".securityContext: restored to pre-hardening snapshot")
		}
		if !reflect.DeepEqual(target[i].Resources, snapC.Resources) {
			target[i].Resources = *snapC.Resources.DeepCopy()
			changes = append(changes, prefix+".resources: restored to pre-hardening snapshot")
		}
	}

	return changes
}

// undoWorkload fetches the latest object, restores its PodSpec fields from the
// snapshot annotation, removes the annotation, and updates the resource.
//
// We use Get + Update wrapped in RetryOnConflict instead of StrategicMergePatch
// because StrategicMergePatch cannot remove fields that were nil/omitted in the
// original PodSpec (such as SecurityContext or ResourceRequirements).
func (c K8S) undoWorkload(ctx context.Context, ns, kind, name string) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		switch kind {
		case "Deployment":
			obj, err := c.client.AppsV1().Deployments(ns).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return fmt.Errorf("getting %s/%s in namespace %s: %w", kind, name, ns, err)
			}
			changed, err := applyUndoToObject(obj.Annotations, &obj.Spec.Template.Spec)
			if err != nil || !changed {
				return err
			}
			_, err = c.client.AppsV1().Deployments(ns).Update(ctx, obj, metav1.UpdateOptions{FieldManager: patchFieldManager})
			return err
		case "StatefulSet":
			obj, err := c.client.AppsV1().StatefulSets(ns).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return fmt.Errorf("getting %s/%s in namespace %s: %w", kind, name, ns, err)
			}
			changed, err := applyUndoToObject(obj.Annotations, &obj.Spec.Template.Spec)
			if err != nil || !changed {
				return err
			}
			_, err = c.client.AppsV1().StatefulSets(ns).Update(ctx, obj, metav1.UpdateOptions{FieldManager: patchFieldManager})
			return err
		case "DaemonSet":
			obj, err := c.client.AppsV1().DaemonSets(ns).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return fmt.Errorf("getting %s/%s in namespace %s: %w", kind, name, ns, err)
			}
			changed, err := applyUndoToObject(obj.Annotations, &obj.Spec.Template.Spec)
			if err != nil || !changed {
				return err
			}
			_, err = c.client.AppsV1().DaemonSets(ns).Update(ctx, obj, metav1.UpdateOptions{FieldManager: patchFieldManager})
			return err
		default:
			return fmt.Errorf("kind not supported for undo: %s", kind)
		}
	})
}

// applyUndoToObject re-validates the snapshot on the freshly fetched object,
// restores the PodSpec fields, and deletes the snapshot annotation.
func applyUndoToObject(annotations map[string]string, podSpec *corev1.PodSpec) (bool, error) {
	snapshot, hasAnnotation, err := parseSnapshot(annotations, podSpec)
	if err != nil {
		return false, err
	}
	if !hasAnnotation {
		// Annotation was removed concurrently; do not touch the resource.
		return false, nil
	}

	restorePodSpec(podSpec, snapshot)
	delete(annotations, hardener.AnnotationSnapshot)
	return true, nil
}
