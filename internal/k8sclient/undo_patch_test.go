package k8sclient

import (
	"context"
	"log/slog"
	"reflect"
	"testing"

	"github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/hardener"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func newTestDeployment(ns, name string) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
		},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{"app": name},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{"app": name},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  name,
							Image: "nginxinc/nginx-unprivileged:1.27-alpine",
						},
					},
				},
			},
		},
	}
}

func assertNoWriteActions(t *testing.T, clientset *fake.Clientset) {
	t.Helper()
	for _, action := range clientset.Actions() {
		verb := action.GetVerb()
		if verb == "update" || verb == "patch" || verb == "create" || verb == "delete" {
			t.Errorf("unexpected write action (%s) executed on %s", verb, action.GetResource().Resource)
		}
	}
}

func TestScanAndUndo_RestoresHardenedWorkloadsAndIdempotent(t *testing.T) {
	ctx := context.Background()

	deploy := newTestDeployment("tenant-a", "gateway")
	originalSpec := deploy.Spec.Template.Spec.DeepCopy()

	sts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "cache", Namespace: "tenant-b"},
		Spec: appsv1.StatefulSetSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "cache"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "cache"}},
				Spec: corev1.PodSpec{
					InitContainers: []corev1.Container{
						{Name: "init-perms", Image: "busybox:1.36"},
					},
					Containers: []corev1.Container{
						{Name: "redis", Image: "redis:7-alpine"},
					},
				},
			},
		},
	}
	originalStsSpec := sts.Spec.Template.Spec.DeepCopy()

	ds := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: "agent", Namespace: "tenant-b"},
		Spec: appsv1.DaemonSetSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "agent"}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "agent"}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{Name: "agent", Image: "fluent/fluent-bit:3.0"},
					},
				},
			},
		},
	}
	originalDsSpec := ds.Spec.Template.Spec.DeepCopy()

	clientset := fake.NewSimpleClientset(deploy, sts, ds)
	k8s := K8S{client: clientset, logger: slog.New(slog.DiscardHandler)}

	// Harden all three workloads across two namespaces.
	hardenRes, err := k8s.ScanAndHarden(ctx, []string{"tenant-a", "tenant-b"}, false)
	if err != nil {
		t.Fatalf("ScanAndHarden failed: %v", err)
	}
	if hardenRes.Summary.Patched != 3 {
		t.Fatalf("expected 3 patched workloads, got %+v", hardenRes.Summary)
	}

	// Undo hardening across both namespaces.
	clientset.ClearActions()
	undoRes, err := k8s.ScanAndUndo(ctx, []string{"tenant-a", "tenant-b"}, false)
	if err != nil {
		t.Fatalf("ScanAndUndo failed: %v", err)
	}
	if undoRes.Summary.Inspected != 3 || undoRes.Summary.Patched != 3 || undoRes.Summary.Skipped != 0 {
		t.Fatalf("unexpected undo summary: %+v", undoRes.Summary)
	}
	for _, r := range undoRes.Results {
		if r.Status != "restored" {
			t.Errorf("expected status restored for %s/%s, got %q", r.Kind, r.Name, r.Status)
		}
	}

	// Verify each workload's PodSpec matches its exact pre-hardening state and annotation is gone.
	gotDeploy, err := clientset.AppsV1().Deployments("tenant-a").Get(ctx, "gateway", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("getting deployment: %v", err)
	}
	if _, exists := gotDeploy.Annotations[hardener.AnnotationSnapshot]; exists {
		t.Errorf("expected snapshot annotation to be removed from deployment")
	}
	if !reflect.DeepEqual(&gotDeploy.Spec.Template.Spec, originalSpec) {
		t.Errorf("deployment spec mismatch after undo:\ngot:  %+v\nwant: %+v", gotDeploy.Spec.Template.Spec, *originalSpec)
	}

	gotSts, err := clientset.AppsV1().StatefulSets("tenant-b").Get(ctx, "cache", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("getting statefulset: %v", err)
	}
	if _, exists := gotSts.Annotations[hardener.AnnotationSnapshot]; exists {
		t.Errorf("expected snapshot annotation to be removed from statefulset")
	}
	if !reflect.DeepEqual(&gotSts.Spec.Template.Spec, originalStsSpec) {
		t.Errorf("statefulset spec mismatch after undo:\ngot:  %+v\nwant: %+v", gotSts.Spec.Template.Spec, *originalStsSpec)
	}

	gotDs, err := clientset.AppsV1().DaemonSets("tenant-b").Get(ctx, "agent", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("getting daemonset: %v", err)
	}
	if _, exists := gotDs.Annotations[hardener.AnnotationSnapshot]; exists {
		t.Errorf("expected snapshot annotation to be removed from daemonset")
	}
	if !reflect.DeepEqual(&gotDs.Spec.Template.Spec, originalDsSpec) {
		t.Errorf("daemonset spec mismatch after undo:\ngot:  %+v\nwant: %+v", gotDs.Spec.Template.Spec, *originalDsSpec)
	}

	// Running ScanAndUndo a second time should skip everything and execute zero writes.
	clientset.ClearActions()
	secondUndo, err := k8s.ScanAndUndo(ctx, []string{"tenant-a", "tenant-b"}, false)
	if err != nil {
		t.Fatalf("second ScanAndUndo failed: %v", err)
	}
	if secondUndo.Summary.Skipped != 3 || secondUndo.Summary.Patched != 0 {
		t.Errorf("expected 3 skipped on second undo, got %+v", secondUndo.Summary)
	}
	assertNoWriteActions(t, clientset)
}

func TestScanAndUndo_SkipsResourcesWithoutAnnotation(t *testing.T) {
	ctx := context.Background()

	deploy := newTestDeployment("tenant-a", "unmanaged")
	deploy.Annotations = map[string]string{"other": "value"}

	sts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "tenant-a"},
		Spec: appsv1.StatefulSetSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "db", Image: "postgres:16"}}},
			},
		},
	}

	ds := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: "node-exporter", Namespace: "tenant-a"},
		Spec: appsv1.DaemonSetSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "exporter", Image: "prom/node-exporter"}}},
			},
		},
	}

	clientset := fake.NewSimpleClientset(deploy, sts, ds)
	k8s := K8S{client: clientset, logger: slog.New(slog.DiscardHandler)}

	res, err := k8s.ScanAndUndo(ctx, []string{"tenant-a"}, false)
	if err != nil {
		t.Fatalf("ScanAndUndo failed: %v", err)
	}
	if res.Summary.Inspected != 3 || res.Summary.Skipped != 3 || res.Summary.Patched != 0 {
		t.Errorf("unexpected summary: %+v", res.Summary)
	}
	for _, r := range res.Results {
		if r.Status != "skipped" {
			t.Errorf("expected skipped for %s/%s, got %q", r.Kind, r.Name, r.Status)
		}
	}
	assertNoWriteActions(t, clientset)
}

func TestScanAndUndo_DryRunDoesNotMutate(t *testing.T) {
	ctx := context.Background()

	deploy := newTestDeployment("tenant-a", "gateway")
	clientset := fake.NewSimpleClientset(deploy)
	k8s := K8S{client: clientset, logger: slog.New(slog.DiscardHandler)}

	if _, err := k8s.ScanAndHarden(ctx, []string{"tenant-a"}, false); err != nil {
		t.Fatalf("ScanAndHarden failed: %v", err)
	}

	clientset.ClearActions()
	res, err := k8s.ScanAndUndo(ctx, []string{"tenant-a"}, true)
	if err != nil {
		t.Fatalf("ScanAndUndo dryRun failed: %v", err)
	}
	if !res.DryRun || res.Summary.Patched != 1 {
		t.Fatalf("unexpected dryRun result: %+v", res)
	}
	if res.Results[0].Status != "would_restore" || len(res.Results[0].Changes) == 0 {
		t.Errorf("expected would_restore with changes, got %+v", res.Results[0])
	}
	assertNoWriteActions(t, clientset)

	// Annotation and hardened fields must still be present after dry-run.
	got, err := clientset.AppsV1().Deployments("tenant-a").Get(ctx, "gateway", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("getting deployment: %v", err)
	}
	if got.Annotations[hardener.AnnotationSnapshot] == "" {
		t.Errorf("expected snapshot annotation to remain after dry-run")
	}
	if got.Spec.Template.Spec.SecurityContext == nil || got.Spec.Template.Spec.SecurityContext.RunAsNonRoot == nil {
		t.Errorf("expected hardened securityContext to remain after dry-run")
	}
}

func TestScanAndUndo_PreservesPreExistingFieldsAndPostHardeningImageUpdate(t *testing.T) {
	ctx := context.Background()

	uid := int64(1000)
	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "api",
			Namespace: "tenant-a",
		},
		Spec: appsv1.DeploymentSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					SecurityContext: &corev1.PodSecurityContext{
						RunAsUser: &uid,
					},
					Containers: []corev1.Container{
						{
							Name:  "api",
							Image: "my-api:v1",
							Resources: corev1.ResourceRequirements{
								Requests: corev1.ResourceList{
									corev1.ResourceMemory: resource.MustParse("128Mi"),
								},
							},
						},
					},
				},
			},
		},
	}

	clientset := fake.NewSimpleClientset(deploy)
	k8s := K8S{client: clientset, logger: slog.New(slog.DiscardHandler)}

	if _, err := k8s.ScanAndHarden(ctx, []string{"tenant-a"}, false); err != nil {
		t.Fatalf("ScanAndHarden failed: %v", err)
	}

	// Simulate an independent deployment rollout updating the container image after hardening.
	hardened, err := clientset.AppsV1().Deployments("tenant-a").Get(ctx, "api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("getting hardened deployment: %v", err)
	}
	hardened.Spec.Template.Spec.Containers[0].Image = "my-api:v2"
	if _, err := clientset.AppsV1().Deployments("tenant-a").Update(ctx, hardened, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("updating image: %v", err)
	}

	if _, err := k8s.ScanAndUndo(ctx, []string{"tenant-a"}, false); err != nil {
		t.Fatalf("ScanAndUndo failed: %v", err)
	}

	restored, err := clientset.AppsV1().Deployments("tenant-a").Get(ctx, "api", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("getting restored deployment: %v", err)
	}

	// Post-hardening image update must be preserved.
	if restored.Spec.Template.Spec.Containers[0].Image != "my-api:v2" {
		t.Errorf("expected image my-api:v2 to be preserved, got %q", restored.Spec.Template.Spec.Containers[0].Image)
	}
	// Pre-existing RunAsUser must be preserved while RunAsNonRoot and SeccompProfile are reverted to nil.
	if restored.Spec.Template.Spec.SecurityContext == nil || restored.Spec.Template.Spec.SecurityContext.RunAsUser == nil || *restored.Spec.Template.Spec.SecurityContext.RunAsUser != uid {
		t.Errorf("expected pre-existing runAsUser=1000 to be preserved, got %+v", restored.Spec.Template.Spec.SecurityContext)
	}
	if restored.Spec.Template.Spec.SecurityContext.RunAsNonRoot != nil {
		t.Errorf("expected runAsNonRoot to be reverted to nil, got %v", *restored.Spec.Template.Spec.SecurityContext.RunAsNonRoot)
	}
	if restored.Spec.Template.Spec.SecurityContext.SeccompProfile != nil {
		t.Errorf("expected seccompProfile to be reverted to nil, got %+v", restored.Spec.Template.Spec.SecurityContext.SeccompProfile)
	}
	// Pre-existing memory request must remain while injected limits and cpu request are removed.
	gotRes := restored.Spec.Template.Spec.Containers[0].Resources
	if len(gotRes.Limits) != 0 {
		t.Errorf("expected limits to be cleared, got %+v", gotRes.Limits)
	}
	if memReq, ok := gotRes.Requests[corev1.ResourceMemory]; !ok || memReq.Cmp(resource.MustParse("128Mi")) != 0 {
		t.Errorf("expected memory request 128Mi, got %+v", gotRes.Requests)
	}
	if _, ok := gotRes.Requests[corev1.ResourceCPU]; ok {
		t.Errorf("expected injected cpu request to be removed, got %+v", gotRes.Requests)
	}
}

func TestScanAndUndo_RejectsCorruptSnapshotSafely(t *testing.T) {
	ctx := context.Background()

	deploy := newTestDeployment("tenant-a", "broken")
	deploy.Annotations = map[string]string{
		hardener.AnnotationSnapshot: "{not-valid-json",
	}

	clientset := fake.NewSimpleClientset(deploy)
	k8s := K8S{client: clientset, logger: slog.New(slog.DiscardHandler)}

	_, err := k8s.ScanAndUndo(ctx, []string{"tenant-a"}, false)
	if err == nil {
		t.Fatalf("expected error for corrupt snapshot JSON, got nil")
	}
	assertNoWriteActions(t, clientset)
}
