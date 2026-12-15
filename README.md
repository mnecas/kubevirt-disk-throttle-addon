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

## Policies

ConfigMap `disk-throttle-policies` in `openshift-cnv`. Each key is a policy name; each value is JSON:

| Field | Meaning |
| --- | --- |
| `totalIopsSec` | Total IOPS |
| `readIopsSec` / `writeIopsSec` | Read or write IOPS |
| `totalBytesSec` | Total bytes/sec |
| `readBytesSec` / `writeBytesSec` | Read or write bytes/sec |
| `totalIopsSecMax` / `readIopsSecMax` / `writeIopsSecMax` | Burst IOPS ceiling |
| `totalBytesSecMax` / `readBytesSecMax` / `writeBytesSecMax` | Burst bytes/sec ceiling |
| `totalIopsSecMaxLength` / `readIopsSecMaxLength` / `writeIopsSecMaxLength` | Burst IOPS window (seconds) |
| `totalBytesSecMaxLength` / `readBytesSecMaxLength` / `writeBytesSecMaxLength` | Burst bytes window (seconds) |
| `sizeIopsSec` | IOPS size accounting |

Use `total*` or `read*`/`write*` for each category (sustained, max, and max length). At least one sustained limit is required. Burst fields are the same libvirt ones used by `<iotune>` / `<throttlegroup>`.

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
  bursty: |
    {"totalBytesSec":1048576,"totalBytesSecMax":10485760,"totalBytesSecMaxLength":2}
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
        addon.kubevirt.io/disk-throttle: '{"*":"gold","datadisk":"fast"}'
        # or a single policy for all disks: addon.kubevirt.io/disk-throttle: gold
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

- Same policy on several disks: they share one IOPS/bandwidth budget.
- Different policies: each disk is limited on its own.
- `*` is the default; a named disk overrides it. Unlisted disks (with no `*`) are unlimited. CD-ROMs are never throttled.

## Limitations

- **Hot-plug:** not throttled. Limits apply only to disks/LUNs present when the domain is defined. Restart the VM to reapply after hot-plug.
- **LUN:** supported at define time; hot-plugged LUNs are not.
- **Shared disks across VMs:** not coordinated. Limits are per VM. Two VMs on the same PVC each get their own budget.
- **Existing `<iotune>`:** that disk is skipped. Libvirt cannot mix `iotune` and throttle filters.
- **CD-ROM:** never throttled.
- **Annotation / policy changes:** resolved at VMI create. Updating the annotation or ConfigMap does not change a running VM.

## Uninstall

```sh
oc delete -f https://github.com/openshift-cnv/kubevirt-disk-throttlegroups/releases/latest/download/disk-throttle-addon-openshift.yaml
```
