package vmi

import (
	"context"
	"encoding/json"
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	"github.com/openshift-cnv/kubevirt-disk-throttlegroups/pkg/hook"
)

func makeVMIRequest(annotations map[string]string) admission.Request {
	raw, _ := json.Marshal(map[string]any{
		"apiVersion": "kubevirt.io/v1",
		"kind":       "VirtualMachineInstance",
		"metadata": map[string]any{
			"name":        "test-vmi",
			"namespace":   "default",
			"annotations": annotations,
		},
		"spec": map[string]any{},
	})
	return admission.Request{
		AdmissionRequest: admissionv1.AdmissionRequest{
			UID:       "test-uid",
			Operation: admissionv1.Create,
			Object:    runtime.RawExtension{Raw: raw},
			Resource: metav1.GroupVersionResource{
				Group: "kubevirt.io", Version: "v1", Resource: "virtualmachineinstances",
			},
		},
	}
}

func findPatchValue(resp admission.Response, path string) any {
	for _, p := range resp.Patches {
		if p.Path == path {
			return p.Value
		}
	}
	return nil
}

var _ = Describe("VMI Mutating Webhook", func() {
	var handler *MutatingHandler

	BeforeEach(func() {
		scheme := runtime.NewScheme()
		Expect(corev1.AddToScheme(scheme)).To(Succeed())
		cm := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      defaultPolicyConfigMap,
				Namespace: defaultPolicyNamespace,
			},
			Data: map[string]string{
				"gold": `{"totalIopsSec":5000}`,
				"fast": `{"readIopsSec":1000}`,
			},
		}
		handler = NewMutatingHandler(fake.NewClientBuilder().WithScheme(scheme).WithObjects(cm).Build())
		Expect(os.Setenv(envSidecarImage, "quay.io/test/disk-throttle-sidecar:latest")).To(Succeed())
		Expect(os.Setenv(envPolicyNamespace, defaultPolicyNamespace)).To(Succeed())
		DeferCleanup(os.Unsetenv, envSidecarImage)
		DeferCleanup(os.Unsetenv, envPolicyNamespace)
	})

	It("resolves policies and injects the sidecar", func() {
		resp := handler.Handle(context.Background(), makeVMIRequest(map[string]string{
			hook.Annotation: `{"*":"gold","datadisk":"fast"}`,
		}))
		Expect(resp.Allowed).To(BeTrue())

		resolved := findPatchValue(resp, "/metadata/annotations/addon.kubevirt.io~1disk-throttle").(string)
		Expect(resolved).To(ContainSubstring(`"totalIopsSec":5000`))

		sidecarsRaw := findPatchValue(resp, "/metadata/annotations/hooks.kubevirt.io~1hookSidecars").(string)
		var sidecars []HookSidecar
		Expect(json.Unmarshal([]byte(sidecarsRaw), &sidecars)).To(Succeed())
		Expect(sidecars[0].Image).To(Equal("quay.io/test/disk-throttle-sidecar:latest"))
	})

	It("resolves a bare policy name", func() {
		resp := handler.Handle(context.Background(), makeVMIRequest(map[string]string{
			hook.Annotation: `gold`,
		}))
		Expect(resp.Allowed).To(BeTrue())
		resolved := findPatchValue(resp, "/metadata/annotations/addon.kubevirt.io~1disk-throttle").(string)
		Expect(resolved).To(ContainSubstring(`"*":"gold"`))
	})

	It("denies unknown policy", func() {
		Expect(handler.Handle(context.Background(), makeVMIRequest(map[string]string{
			hook.Annotation: `{"*":"missing"}`,
		})).Allowed).To(BeFalse())
	})

	It("accepts an already resolved annotation on reinvocation", func() {
		resp := handler.Handle(context.Background(), makeVMIRequest(map[string]string{
			hook.Annotation: `{"groups":{"gold":{"totalIopsSec":5000}},"disks":{"*":"gold"}}`,
		}))
		Expect(resp.Allowed).To(BeTrue())
	})
})
