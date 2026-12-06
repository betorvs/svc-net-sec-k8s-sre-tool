package hardener

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

const AnnotationSnapshot = "net-sec.sre.tool/pre-hardening-snapshot"

type ResourceDefaults struct {
	ReqCPU    resource.Quantity
	ReqMemory resource.Quantity
	LimCPU    resource.Quantity
	LimMemory resource.Quantity
}

func DefaultResources() ResourceDefaults {
	return ResourceDefaults{
		ReqCPU:    resource.MustParse("50m"),
		ReqMemory: resource.MustParse("64Mi"),
		LimCPU:    resource.MustParse("250m"),
		LimMemory: resource.MustParse("256Mi"),
	}
}

// HardenPodSpec mutates the PodSpec in-place and returns human-readable diff lines.
func HardenPodSpec(spec *corev1.PodSpec, defaults ResourceDefaults) []string {
	var changes []string

	// 1. Pod-level SecurityContext
	if spec.SecurityContext == nil {
		spec.SecurityContext = &corev1.PodSecurityContext{}
	}
	if spec.SecurityContext.RunAsNonRoot == nil {
		v := true
		spec.SecurityContext.RunAsNonRoot = &v
		changes = append(changes, "pod.securityContext.runAsNonRoot: nil -> true")
	}
	if spec.SecurityContext.SeccompProfile == nil {
		spec.SecurityContext.SeccompProfile = &corev1.SeccompProfile{
			Type: corev1.SeccompProfileTypeRuntimeDefault,
		}
		changes = append(changes, "pod.securityContext.seccompProfile: nil -> RuntimeDefault")
	}

	// 2. InitContainers + Containers
	for i := range spec.InitContainers {
		changes = append(changes, hardenContainer(&spec.InitContainers[i], "initContainer", defaults)...)
	}
	for i := range spec.Containers {
		changes = append(changes, hardenContainer(&spec.Containers[i], "container", defaults)...)
	}

	return changes
}

func hardenContainer(c *corev1.Container, kind string, defaults ResourceDefaults) []string {
	var changes []string
	prefix := fmt.Sprintf("%s[%s]", kind, c.Name)

	// Container SecurityContext
	if c.SecurityContext == nil {
		c.SecurityContext = &corev1.SecurityContext{}
	}
	if c.SecurityContext.AllowPrivilegeEscalation == nil {
		v := false
		c.SecurityContext.AllowPrivilegeEscalation = &v
		changes = append(changes, prefix+".securityContext.allowPrivilegeEscalation: nil -> false")
	}
	if !hasDropAll(c.SecurityContext.Capabilities) {
		if c.SecurityContext.Capabilities == nil {
			c.SecurityContext.Capabilities = &corev1.Capabilities{}
		}
		c.SecurityContext.Capabilities.Drop = append(c.SecurityContext.Capabilities.Drop, "ALL")
		changes = append(changes, prefix+".securityContext.capabilities.drop: added ALL")
	}

	// Resources with request <= limit clamping
	changes = append(changes, ensureResourcePair(&c.Resources, corev1.ResourceCPU, defaults.ReqCPU, defaults.LimCPU, prefix)...)
	changes = append(changes, ensureResourcePair(&c.Resources, corev1.ResourceMemory, defaults.ReqMemory, defaults.LimMemory, prefix)...)

	return changes
}

func ensureResourcePair(res *corev1.ResourceRequirements, name corev1.ResourceName, defReq, defLim resource.Quantity, prefix string) []string {
	var changes []string
	if res.Requests == nil {
		res.Requests = corev1.ResourceList{}
	}
	if res.Limits == nil {
		res.Limits = corev1.ResourceList{}
	}

	req, hasReq := res.Requests[name]
	lim, hasLim := res.Limits[name]

	if !hasReq {
		chosenReq := defReq.DeepCopy()
		// If existing limit is smaller than our default request, clamp request down to limit.
		if hasLim && lim.Cmp(chosenReq) < 0 {
			chosenReq = lim.DeepCopy()
		}
		res.Requests[name] = chosenReq
		req = chosenReq
		changes = append(changes, fmt.Sprintf("%s.resources.requests.%s: nil -> %s", prefix, name, chosenReq.String()))
	}

	if !hasLim {
		chosenLim := defLim.DeepCopy()
		// If existing request is larger than our default limit, clamp limit up to request.
		if req.Cmp(chosenLim) > 0 {
			chosenLim = req.DeepCopy()
		}
		res.Limits[name] = chosenLim
		changes = append(changes, fmt.Sprintf("%s.resources.limits.%s: nil -> %s", prefix, name, chosenLim.String()))
	}

	return changes
}

func hasDropAll(caps *corev1.Capabilities) bool {
	if caps == nil {
		return false
	}
	for _, d := range caps.Drop {
		if d == "ALL" {
			return true
		}
	}
	return false
}
