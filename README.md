# kubevirt-disk-throttle-addon

Applies libvirt disk I/O throttle groups to VMs. Admins define named policies in a ConfigMap; VMs pick a policy per disk via annotation.

Requires OpenShift Virtualization 4.22+ and the `Sidecar` feature gate.

## Install

Enable the Sidecar feature gate, then apply the release:

```sh
oc annotate --overwrite -n openshift-cnv hco kubevirt-hyperconverged \
  kubevirt.kubevirt.io/jsonpatch='[{"op": "add", "path": "/spec/configuration/developerConfiguration/featureGates/-", "value": "Sidecar"}]'

oc apply -f https://github.com/openshift-cnv/kubevirt-disk-throttlegroups/releases/latest/download/disk-throttle-addon-openshift.yaml
```

## Use

Policies live in ConfigMap `disk-throttle-policies` (namespace `openshift-cnv`):

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: disk-throttle-policies
  namespace: openshift-cnv
data:
  gold: |
    {"totalIopsSec":5000,"totalBytesSec":104857600}
  fast: |
    {"readIopsSec":1000,"writeIopsSec":500}
```

Annotate the VM under `spec.template.metadata.annotations` (`*` = default; named disks override):

```yaml
apiVersion: kubevirt.io/v1
kind: VirtualMachine
metadata:
  name: my-vm
spec:
  running: true
  template:
    metadata:
      annotations:
        kubevirt.io/disk-throttle: '{"*":"gold","datadisk":"fast"}'
        # or a single policy for all disks: kubevirt.io/disk-throttle: gold
    spec:
      domain:
        devices:
          disks:
            - name: rootdisk
              disk:
                bus: virtio
            - name: datadisk
              disk:
                bus: virtio
```


## Uninstall

```sh
oc delete -f https://github.com/openshift-cnv/kubevirt-disk-throttlegroups/releases/latest/download/disk-throttle-addon-openshift.yaml
# or: make undeploy-openshift
```
