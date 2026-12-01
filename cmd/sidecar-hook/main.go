package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/spf13/pflag"

	"github.com/openshift-cnv/kubevirt-disk-throttlegroups/pkg/hook"
)

func onDefineDomain(vmiJSON, domainXML []byte) (string, error) {
	var vmi struct {
		Metadata struct {
			Annotations map[string]string `json:"annotations"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(vmiJSON, &vmi); err != nil {
		return "", fmt.Errorf("failed to unmarshal VMI: %w", err)
	}

	raw := strings.TrimSpace(vmi.Metadata.Annotations[hook.Annotation])
	if raw == "" {
		return string(domainXML), nil
	}
	spec, err := hook.ParseResolved(raw)
	if err != nil {
		return "", err
	}

	modified, err := hook.SetThrottleGroups(domainXML, spec)
	if err != nil {
		return "", fmt.Errorf("failed to set throttle groups: %w", err)
	}
	log.Printf("applied kvth-* throttle groups")
	return string(modified), nil
}

func main() {
	var vmiJSON, domainXML string
	pflag.StringVar(&vmiJSON, "vmi", "", "VMI spec in JSON format")
	pflag.StringVar(&domainXML, "domain", "", "Domain spec in XML format")
	pflag.Parse()

	logger := log.New(os.Stderr, "disk-throttle-hook ", log.Ldate)
	if vmiJSON == "" || domainXML == "" {
		logger.Printf("Bad input vmi=%d, domain=%d", len(vmiJSON), len(domainXML))
		os.Exit(1)
	}

	result, err := onDefineDomain([]byte(vmiJSON), []byte(domainXML))
	if err != nil {
		logger.Printf("onDefineDomain failed: %s", err)
		panic(err)
	}
	fmt.Println(result)
}
