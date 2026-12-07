package main

import (
	"log"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	ctrllog "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	vmimutate "github.com/openshift-cnv/kubevirt-disk-throttlegroups/pkg/webhook/vmi"
)

func main() {
	ctrllog.SetLogger(zap.New())
	scheme := runtime.NewScheme()
	utilruntime.Must(corev1.AddToScheme(scheme))

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme: scheme,
		// Policy ConfigMap lives in openshift-cnv; avoid a cluster-scoped ConfigMap informer.
		Client: client.Options{
			Cache: &client.CacheOptions{
				DisableFor: []client.Object{&corev1.ConfigMap{}},
			},
		},
		WebhookServer: webhook.NewServer(webhook.Options{
			Port:    8443,
			CertDir: "/tmp/k8s-webhook-server/serving-certs",
		}),
		Metrics: metricsserver.Options{
			BindAddress: "0",
		},
		HealthProbeBindAddress: ":8081",
	})
	if err != nil {
		log.Fatalf("failed to create manager: %v", err)
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		log.Fatalf("failed to set up health check: %v", err)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		log.Fatalf("failed to set up ready check: %v", err)
	}

	hookServer := mgr.GetWebhookServer()
	hookServer.Register("/mutate-vmi", &webhook.Admission{
		Handler: vmimutate.NewMutatingHandler(mgr.GetClient()),
	})

	log.Println("starting disk-throttle webhook server on port 8443")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		log.Fatalf("webhook server exited with error: %v", err)
	}
}
