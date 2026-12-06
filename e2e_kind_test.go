package e2ekind_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/betorvs/svc-net-sec-k8s-sre-tool/internal/k8sclient"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
	"sigs.k8s.io/e2e-framework/klient/decoder"
	"sigs.k8s.io/e2e-framework/klient/k8s"
	"sigs.k8s.io/e2e-framework/klient/k8s/resources"
	"sigs.k8s.io/e2e-framework/klient/wait"
	"sigs.k8s.io/e2e-framework/klient/wait/conditions"
	"sigs.k8s.io/e2e-framework/pkg/env"
	"sigs.k8s.io/e2e-framework/pkg/envconf"
	"sigs.k8s.io/e2e-framework/pkg/envfuncs"
	"sigs.k8s.io/e2e-framework/pkg/features"
	"sigs.k8s.io/e2e-framework/support/kind"
	"sigs.k8s.io/e2e-framework/third_party/helm"
)

const (
	calicoManifestURL   = "https://raw.githubusercontent.com/projectcalico/calico/v3.33.1/manifests/calico.yaml"
	kindConfigPath      = "deploy/kind-config.yaml"
	sampleWorkloadsPath = "deploy/sample-workloads.yaml"
	chartPath           = "deploy/chart"
	imageRepository     = "betorvs/server-net-sec"
	helmReleaseName     = "server"
	toolDeploymentName  = "server-net-sec-sre-tool"
	toolServicePort     = 8080
)

var (
	testenv   env.Environment
	namespace string
	version   string
)

func TestMain(m *testing.M) {
	rawVersion := os.Getenv("VERSION")
	if rawVersion == "" {
		// Allow `go test ./...` / `task unit` to run without spinning up a Kind cluster.
		os.Exit(m.Run())
	}

	// Taskfile's e2e-tests target builds `0.1.0-beta<VERSION>` while passing `<VERSION>` in env.
	if strings.HasPrefix(rawVersion, "0.1.0-beta") || strings.Contains(rawVersion, ".") {
		version = rawVersion
	} else {
		version = "0.1.0-beta" + rawVersion
	}

	testenv = env.New()
	kindClusterName := envconf.RandomName("e2e-test", 16)
	namespace = "sre-tool"

	// Create Kind cluster with disableDefaultCNI: true, install Calico, create namespace, and load the built image.
	testenv.Setup(
		envfuncs.CreateClusterWithConfig(kind.NewProvider(), kindClusterName, kindConfigPath),
		installCalico(),
		envfuncs.CreateNamespace(namespace),
		envfuncs.LoadDockerImageToCluster(kindClusterName, fmt.Sprintf("%s:%s", imageRepository, version)),
	)

	testenv.Finish(
		envfuncs.DeleteNamespace(namespace),
		envfuncs.DestroyCluster(kindClusterName),
	)

	os.Exit(testenv.Run(m))
}

// installCalico applies the Calico CNI manifest and waits for Calico and CoreDNS
// to become ready so NetworkPolicy enforcement and cluster DNS work properly.
func installCalico() env.Func {
	return func(ctx context.Context, cfg *envconf.Config) (context.Context, error) {
		cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", cfg.KubeconfigFile(), "apply", "-f", calicoManifestURL)
		if out, err := cmd.CombinedOutput(); err != nil {
			return ctx, fmt.Errorf("applying calico manifest: %w\noutput: %s", err, string(out))
		}

		r, err := resources.New(cfg.Client().RESTConfig())
		if err != nil {
			return ctx, fmt.Errorf("creating klient resources: %w", err)
		}

		calicoDS := &appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Name: "calico-node", Namespace: "kube-system"}}
		err = wait.For(conditions.New(r).ResourceMatch(calicoDS, func(obj k8s.Object) bool {
			ds, ok := obj.(*appsv1.DaemonSet)
			if !ok {
				return false
			}
			return ds.Status.DesiredNumberScheduled > 0 &&
				ds.Status.NumberReady == ds.Status.DesiredNumberScheduled &&
				ds.Status.NumberUnavailable == 0
		}), wait.WithTimeout(3*time.Minute), wait.WithInterval(3*time.Second))
		if err != nil {
			return ctx, fmt.Errorf("waiting for daemonset/calico-node: %w", err)
		}

		if err := waitForDeploymentReady(ctx, r, "kube-system", "calico-kube-controllers", 3*time.Minute); err != nil {
			return ctx, fmt.Errorf("waiting for deployment/calico-kube-controllers: %w", err)
		}
		if err := waitForDeploymentReady(ctx, r, "kube-system", "coredns", 3*time.Minute); err != nil {
			return ctx, fmt.Errorf("waiting for deployment/coredns: %w", err)
		}

		return ctx, nil
	}
}

func TestVerifyE2E(t *testing.T) {
	if os.Getenv("VERSION") == "" {
		t.Skip("skipping Kind E2E test: VERSION env var is not set")
	}

	t.Logf("Running E2E verification with image tag: %s", version)

	f := features.New("verify net-sec-sre-tool end-to-end").
		Setup(func(ctx context.Context, t *testing.T, cfg *envconf.Config) context.Context {
			r, err := resources.New(cfg.Client().RESTConfig())
			if err != nil {
				t.Fatalf("failed to create klient resources: %v", err)
			}

			// 1. Install the tool Helm chart and wait for readiness.
			helmMgr := helm.New(cfg.KubeconfigFile())
			err = helmMgr.RunInstall(
				helm.WithName(helmReleaseName),
				helm.WithNamespace(namespace),
				helm.WithReleaseName(helmReleaseName),
				helm.WithChart(chartPath),
				helm.WithArgs(
					"--set", "image.tag="+version,
					"--set", "image.repository="+imageRepository,
				),
				helm.WithWait(),
				helm.WithTimeout("120s"),
			)
			if err != nil {
				t.Fatalf("failed to install helm chart: %v", err)
			}

			if err := waitForDeploymentReady(ctx, r, namespace, toolDeploymentName, 2*time.Minute); err != nil {
				t.Fatalf("tool deployment not ready: %v", err)
			}

			// 2. Apply deploy/sample-workloads.yaml and wait for all sample deployments.
			if err := applyManifestFile(ctx, r, sampleWorkloadsPath); err != nil {
				t.Fatalf("failed to apply %s: %v", sampleWorkloadsPath, err)
			}

			for _, target := range []struct {
				ns   string
				name string
			}{
				{ns: "tenant-a", name: "gateway"},
				{ns: "tenant-b", name: "dashboard"},
				{ns: "tenant-c", name: "observer"},
				{ns: "tenant-d", name: "partial"},
			} {
				if err := waitForDeploymentReady(ctx, r, target.ns, target.name, 2*time.Minute); err != nil {
					t.Fatalf("sample workload %s/%s not ready: %v", target.ns, target.name, err)
				}
			}

			return ctx
		}).
		Assess("[1/6] baseline connectivity", func(ctx context.Context, t *testing.T, cfg *envconf.Config) context.Context {
			r := mustResources(t, cfg)

			assertHTTPReachable(ctx, t, r, "tenant-a", "gateway", "http://dashboard.tenant-b.svc.cluster.local:8080")
			assertHTTPReachable(ctx, t, r, "tenant-b", "dashboard", "http://gateway.tenant-a.svc.cluster.local:8080")
			assertHTTPReachable(ctx, t, r, "tenant-a", "gateway", "http://observer.tenant-c.svc.cluster.local:8080")

			return ctx
		}).
		Assess("[2/6 - 4/6] network isolation blocks A<->B, preserves C and DNS, and restores on delete", func(ctx context.Context, t *testing.T, cfg *envconf.Config) context.Context {
			r := mustResources(t, cfg)
			baseURL, stopPF := startToolPortForward(ctx, t, r)
			defer stopPF()

			httpClient := &http.Client{Timeout: 10 * time.Second}

			// Enable isolation between tenant-a/gateway and tenant-b/dashboard.
			isoReqBody := `{
				"a": {"namespace": "tenant-a", "selector": {"app": "gateway"}},
				"b": {"namespace": "tenant-b", "selector": {"app": "dashboard"}}
			}`
			bodyBytes, statusCode, err := doJSONRequest(ctx, httpClient, http.MethodPost, baseURL+"/api/v1/isolations", isoReqBody)
			if err != nil {
				t.Fatalf("POST /api/v1/isolations failed: %v", err)
			}
			if statusCode != http.StatusOK && statusCode != http.StatusCreated {
				t.Fatalf("unexpected POST /api/v1/isolations status %d: %s", statusCode, string(bodyBytes))
			}

			var isoResp struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(bodyBytes, &isoResp); err != nil || isoResp.ID == "" {
				t.Fatalf("failed to parse isolation id from %q: %v", string(bodyBytes), err)
			}
			t.Logf("Created isolation ID: %s", isoResp.ID)

			// Verify A<->B is blocked while tenant-c and DNS keep working.
			if err := waitForHTTPState(ctx, r, false, "tenant-a", "gateway", "http://dashboard.tenant-b.svc.cluster.local:8080"); err != nil {
				t.Fatalf("expected tenant-a/gateway -> tenant-b/dashboard to be blocked: %v", err)
			}
			if err := waitForHTTPState(ctx, r, false, "tenant-b", "dashboard", "http://gateway.tenant-a.svc.cluster.local:8080"); err != nil {
				t.Fatalf("expected tenant-b/dashboard -> tenant-a/gateway to be blocked: %v", err)
			}

			assertHTTPReachable(ctx, t, r, "tenant-a", "gateway", "http://observer.tenant-c.svc.cluster.local:8080")
			if err := execInDeploymentPod(ctx, r, "tenant-a", "gateway", []string{"nslookup", "kubernetes.default.svc.cluster.local"}); err != nil {
				t.Fatalf("expected DNS lookup to succeed during isolation: %v", err)
			}

			// Disable isolation and verify connectivity returns.
			delReq, err := http.NewRequestWithContext(ctx, http.MethodDelete, baseURL+"/api/v1/isolations/"+isoResp.ID, nil)
			if err != nil {
				t.Fatalf("creating DELETE request: %v", err)
			}
			delResp, err := httpClient.Do(delReq)
			if err != nil {
				t.Fatalf("DELETE /api/v1/isolations/%s failed: %v", isoResp.ID, err)
			}
			_ = delResp.Body.Close()
			if delResp.StatusCode != http.StatusNoContent && delResp.StatusCode != http.StatusOK {
				t.Fatalf("unexpected DELETE status %d", delResp.StatusCode)
			}

			if err := waitForHTTPState(ctx, r, true, "tenant-a", "gateway", "http://dashboard.tenant-b.svc.cluster.local:8080"); err != nil {
				t.Fatalf("expected tenant-a/gateway -> tenant-b/dashboard to recover: %v", err)
			}
			if err := waitForHTTPState(ctx, r, true, "tenant-b", "dashboard", "http://gateway.tenant-a.svc.cluster.local:8080"); err != nil {
				t.Fatalf("expected tenant-b/dashboard -> tenant-a/gateway to recover: %v", err)
			}

			return ctx
		}).
		Assess("[5/6 - 6/6] workload hardening dry-run, apply, and rollout verification", func(ctx context.Context, t *testing.T, cfg *envconf.Config) context.Context {
			r := mustResources(t, cfg)
			baseURL, stopPF := startToolPortForward(ctx, t, r)
			defer stopPF()

			httpClient := &http.Client{Timeout: 15 * time.Second}

			// Step 5: dryRun=true preview.
			dryBytes, dryStatus, err := doJSONRequest(ctx, httpClient, http.MethodPost, baseURL+"/api/v1/hardening", `{"namespaces": ["tenant-a", "tenant-b"], "dryRun": true}`)
			if err != nil {
				t.Fatalf("POST /api/v1/hardening (dryRun=true) failed: %v", err)
			}
			if dryStatus != http.StatusOK {
				t.Fatalf("unexpected dry-run status %d: %s", dryStatus, string(dryBytes))
			}

			var dryResult k8sclient.HardenerResult
			if err := json.Unmarshal(dryBytes, &dryResult); err != nil {
				t.Fatalf("unmarshaling dry-run response: %v", err)
			}
			if !dryResult.DryRun || dryResult.Summary.Patched == 0 {
				t.Fatalf("expected dryRun=true with pending patches, got %+v", dryResult)
			}
			hasWouldPatch := false
			for _, res := range dryResult.Results {
				if res.Status == "would_patch" {
					hasWouldPatch = true
					break
				}
			}
			if !hasWouldPatch {
				t.Fatalf("expected at least one 'would_patch' result, got %+v", dryResult.Results)
			}

			// Step 6: dryRun=false apply and verify rollout + hardened fields.
			applyBytes, applyStatus, err := doJSONRequest(ctx, httpClient, http.MethodPost, baseURL+"/api/v1/hardening", `{"namespaces": ["tenant-a", "tenant-b"], "dryRun": false}`)
			if err != nil {
				t.Fatalf("POST /api/v1/hardening (dryRun=false) failed: %v", err)
			}
			if applyStatus != http.StatusOK {
				t.Fatalf("unexpected hardening apply status %d: %s", applyStatus, string(applyBytes))
			}

			if err := waitForDeploymentReady(ctx, r, "tenant-a", "gateway", 90*time.Second); err != nil {
				t.Fatalf("gateway rollout after hardening failed: %v", err)
			}
			if err := waitForDeploymentReady(ctx, r, "tenant-b", "dashboard", 90*time.Second); err != nil {
				t.Fatalf("dashboard rollout after hardening failed: %v", err)
			}

			var gateway appsv1.Deployment
			if err := r.Get(ctx, "gateway", "tenant-a", &gateway); err != nil {
				t.Fatalf("getting tenant-a/gateway: %v", err)
			}
			podSC := gateway.Spec.Template.Spec.SecurityContext
			if podSC == nil || podSC.RunAsNonRoot == nil || !*podSC.RunAsNonRoot {
				t.Fatalf("expected runAsNonRoot=true on tenant-a/gateway, got %+v", podSC)
			}
			memLimit := gateway.Spec.Template.Spec.Containers[0].Resources.Limits[corev1.ResourceMemory]
			if memLimit.IsZero() {
				t.Fatalf("expected non-zero memory limit on tenant-a/gateway")
			}

			return ctx
		}).
		Teardown(func(ctx context.Context, t *testing.T, cfg *envconf.Config) context.Context {
			r := mustResources(t, cfg)
			if err := deleteManifestFile(ctx, r, sampleWorkloadsPath); err != nil {
				t.Logf("warning: deleting %s: %v", sampleWorkloadsPath, err)
			}

			helmMgr := helm.New(cfg.KubeconfigFile())
			if err := helmMgr.RunUninstall(helm.WithName(helmReleaseName), helm.WithNamespace(namespace)); err != nil {
				t.Fatalf("failed to uninstall server helm chart: %v", err)
			}
			return ctx
		}).
		Feature()

	testenv.Test(t, f)
}

func mustResources(t *testing.T, cfg *envconf.Config) *resources.Resources {
	t.Helper()
	r, err := resources.New(cfg.Client().RESTConfig())
	if err != nil {
		t.Fatalf("creating klient resources: %v", err)
	}
	return r
}

func doJSONRequest(ctx context.Context, client *http.Client, method, url, payload string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func applyManifestFile(ctx context.Context, r *resources.Resources, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return decoder.DecodeEach(ctx, f, decoder.CreateIgnoreAlreadyExists(r))
}

func deleteManifestFile(ctx context.Context, r *resources.Resources, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return decoder.DecodeEach(ctx, f, decoder.DeleteIgnoreNotFound(r))
}

// waitForDeploymentReady waits until the deployment has observed the latest
// generation and all desired replicas are updated, ready, and available.
func waitForDeploymentReady(ctx context.Context, r *resources.Resources, ns, name string, timeout time.Duration) error {
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}}
	return wait.For(conditions.New(r).ResourceMatch(dep, func(obj k8s.Object) bool {
		d, ok := obj.(*appsv1.Deployment)
		if !ok || d.Spec.Replicas == nil {
			return false
		}
		desired := *d.Spec.Replicas
		return desired > 0 &&
			d.Status.ObservedGeneration >= d.Generation &&
			d.Status.UpdatedReplicas == desired &&
			d.Status.ReadyReplicas == desired &&
			d.Status.AvailableReplicas == desired
	}), wait.WithTimeout(timeout), wait.WithInterval(2*time.Second))
}

// startToolPortForward opens a client-go port-forward to a running pod of
// server-net-sec-sre-tool on an ephemeral localhost port and verifies /healthz.
func startToolPortForward(ctx context.Context, t *testing.T, r *resources.Resources) (string, func()) {
	t.Helper()

	pod, err := findRunningPod(ctx, r, namespace, toolDeploymentName)
	if err != nil {
		t.Fatalf("finding %s pod: %v", toolDeploymentName, err)
	}

	restCfg := r.GetConfig()
	clientset, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		t.Fatalf("creating clientset for port-forward: %v", err)
	}

	req := clientset.CoreV1().RESTClient().Post().
		Resource("pods").
		Namespace(namespace).
		Name(pod.Name).
		SubResource("portforward")

	transport, upgrader, err := spdy.RoundTripperFor(restCfg)
	if err != nil {
		t.Fatalf("creating spdy round tripper: %v", err)
	}

	dialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, req.URL())
	stopChan := make(chan struct{}, 1)
	readyChan := make(chan struct{})
	errChan := make(chan error, 1)

	pf, err := portforward.New(dialer, []string{fmt.Sprintf("0:%d", toolServicePort)}, stopChan, readyChan, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("creating port-forwarder: %v", err)
	}

	go func() {
		errChan <- pf.ForwardPorts()
	}()

	select {
	case <-readyChan:
	case err := <-errChan:
		t.Fatalf("port-forward exited before becoming ready: %v", err)
	case <-time.After(15 * time.Second):
		close(stopChan)
		t.Fatalf("timed out waiting for port-forward to become ready")
	}

	ports, err := pf.GetPorts()
	if err != nil || len(ports) == 0 {
		close(stopChan)
		t.Fatalf("getting forwarded local port: %v", err)
	}

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", ports[0].Local)
	healthClient := &http.Client{Timeout: 2 * time.Second}
	ready := false
	for range 20 {
		resp, err := healthClient.Get(baseURL + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	if !ready {
		close(stopChan)
		t.Fatalf("/healthz did not respond with 200 OK on %s", baseURL)
	}

	return baseURL, func() {
		close(stopChan)
	}
}

func findRunningPod(ctx context.Context, r *resources.Resources, ns, appName string) (corev1.Pod, error) {
	var podList corev1.PodList
	if err := r.WithNamespace(ns).List(ctx, &podList); err != nil {
		return corev1.Pod{}, err
	}
	for _, p := range podList.Items {
		if strings.HasPrefix(p.Name, appName) && p.DeletionTimestamp == nil && p.Status.Phase == corev1.PodRunning {
			for _, cond := range p.Status.Conditions {
				if cond.Type == corev1.PodReady && cond.Status == corev1.ConditionTrue {
					return p, nil
				}
			}
		}
	}
	return corev1.Pod{}, fmt.Errorf("no ready running pod found in %s with prefix %q", ns, appName)
}

func execInDeploymentPod(ctx context.Context, r *resources.Resources, ns, appName string, command []string) error {
	pod, err := findRunningPod(ctx, r, ns, appName)
	if err != nil {
		return err
	}
	if len(pod.Spec.Containers) == 0 {
		return fmt.Errorf("pod %s/%s has no containers", ns, pod.Name)
	}
	var stdout, stderr bytes.Buffer
	err = r.ExecInPod(ctx, ns, pod.Name, pod.Spec.Containers[0].Name, command, &stdout, &stderr)
	if err != nil {
		return fmt.Errorf("%w (stdout=%q stderr=%q)", err, stdout.String(), stderr.String())
	}
	return nil
}

func checkHTTP(ctx context.Context, r *resources.Resources, ns, deployName, targetURL string) error {
	return execInDeploymentPod(ctx, r, ns, deployName, []string{
		"wget", "-q", "-O", "/dev/null", "-T", "3", targetURL,
	})
}

func assertHTTPReachable(ctx context.Context, t *testing.T, r *resources.Resources, ns, deployName, targetURL string) {
	t.Helper()
	if err := checkHTTP(ctx, r, ns, deployName, targetURL); err != nil {
		t.Fatalf("expected %s/%s -> %s to succeed: %v", ns, deployName, targetURL, err)
	}
}

func waitForHTTPState(ctx context.Context, r *resources.Resources, expectSuccess bool, ns, deployName, targetURL string) error {
	var lastErr error
	for range 15 {
		err := checkHTTP(ctx, r, ns, deployName, targetURL)
		if expectSuccess && err == nil {
			return nil
		}
		if !expectSuccess && err != nil {
			return nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(1 * time.Second):
		}
	}
	if expectSuccess {
		return fmt.Errorf("timed out waiting for %s/%s -> %s to succeed: last err: %v", ns, deployName, targetURL, lastErr)
	}
	return fmt.Errorf("timed out waiting for %s/%s -> %s to be blocked", ns, deployName, targetURL)
}
