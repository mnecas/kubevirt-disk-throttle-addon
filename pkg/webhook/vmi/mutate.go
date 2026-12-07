package vmi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/openshift-cnv/kubevirt-disk-throttlegroups/pkg/hook"
)

const (
	annotationHookSidecars = "hooks.kubevirt.io/hookSidecars"
	defaultSidecarImage    = "IMAGE_PLACEHOLDER"
	envSidecarImage           = "SIDECAR_IMAGE"
	envPolicyConfigMap        = "POLICY_CONFIGMAP"
	envPolicyNamespace        = "POLICY_NAMESPACE"
	defaultPolicyConfigMap    = "disk-throttle-policies"
	defaultPolicyNamespace    = "openshift-cnv"
)

type HookSidecar struct {
	Image           string `json:"image"`
	ImagePullPolicy string `json:"imagePullPolicy,omitempty"`
}

type MutatingHandler struct {
	Client client.Client
}

func NewMutatingHandler(c client.Client) *MutatingHandler {
	return &MutatingHandler{Client: c}
}

func (h *MutatingHandler) Handle(ctx context.Context, req admission.Request) admission.Response {
	if req.Operation != admissionv1.Create {
		return admission.Allowed("only mutating on create")
	}

	var obj map[string]any
	if err := json.Unmarshal(req.Object.Raw, &obj); err != nil {
		return admission.Errored(http.StatusBadRequest, fmt.Errorf("failed to parse VMI: %w", err))
	}

	metadata, _ := obj["metadata"].(map[string]any)
	if metadata == nil {
		return admission.Allowed("no metadata")
	}
	annotations, _ := metadata["annotations"].(map[string]any)
	if annotations == nil {
		return admission.Allowed("no annotations")
	}

	raw, _ := annotations[hook.Annotation].(string)
	if strings.TrimSpace(raw) == "" {
		return admission.Allowed("no disk-throttle annotation")
	}

	// Skip resolve on reinvocation when groups are already present.
	if _, err := hook.ParseResolved(raw); err != nil {
		disks, err := hook.ParseUser(raw)
		if err != nil {
			return admission.Denied(err.Error())
		}

		cm, err := h.policyConfigMap(ctx)
		if err != nil {
			return admission.Denied(err.Error())
		}

		groups := map[string]hook.Limits{}
		for _, name := range disks {
			if strings.TrimSpace(name) == "" {
				return admission.Denied("invalid disk throttle annotation: empty policy name")
			}
			if _, ok := groups[name]; ok {
				continue
			}
			policyRaw, ok := cm.Data[name]
			if !ok || strings.TrimSpace(policyRaw) == "" {
				return admission.Denied(fmt.Sprintf("disk throttle policy %q not found in ConfigMap %q", name, cm.Name))
			}
			limits, err := hook.ParseLimits(name, policyRaw)
			if err != nil {
				return admission.Denied(err.Error())
			}
			groups[name] = limits
		}

		resolved, err := json.Marshal(&hook.Spec{Groups: groups, Disks: disks})
		if err != nil {
			return admission.Errored(http.StatusInternalServerError, err)
		}
		annotations[hook.Annotation] = string(resolved)
	}

	sidecarImage := os.Getenv(envSidecarImage)
	if sidecarImage == "" {
		sidecarImage = defaultSidecarImage
	}

	var sidecars []HookSidecar
	if existing, ok := annotations[annotationHookSidecars].(string); ok && existing != "" {
		if err := json.Unmarshal([]byte(existing), &sidecars); err != nil {
			return admission.Errored(http.StatusBadRequest,
				fmt.Errorf("failed to parse existing hookSidecars annotation: %w", err))
		}
	}
	already := false
	for _, sc := range sidecars {
		if sc.Image == sidecarImage {
			already = true
			break
		}
	}
	if !already {
		sidecars = append(sidecars, HookSidecar{Image: sidecarImage, ImagePullPolicy: "IfNotPresent"})
		sidecarsJSON, err := json.Marshal(sidecars)
		if err != nil {
			return admission.Errored(http.StatusInternalServerError,
				fmt.Errorf("failed to marshal sidecars: %w", err))
		}
		annotations[annotationHookSidecars] = string(sidecarsJSON)
	}

	modifiedRaw, err := json.Marshal(obj)
	if err != nil {
		return admission.Errored(http.StatusInternalServerError,
			fmt.Errorf("failed to marshal modified VMI: %w", err))
	}
	return admission.PatchResponseFromRaw(req.Object.Raw, modifiedRaw)
}

func (h *MutatingHandler) policyConfigMap(ctx context.Context) (*corev1.ConfigMap, error) {
	cmName := os.Getenv(envPolicyConfigMap)
	if cmName == "" {
		cmName = defaultPolicyConfigMap
	}
	ns := os.Getenv(envPolicyNamespace)
	if ns == "" {
		ns = defaultPolicyNamespace
	}

	var cm corev1.ConfigMap
	if err := h.Client.Get(ctx, types.NamespacedName{Namespace: ns, Name: cmName}, &cm); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("disk throttle policy ConfigMap %q not found in namespace %q", cmName, ns)
		}
		return nil, fmt.Errorf("failed to read disk throttle policies: %w", err)
	}
	return &cm, nil
}
