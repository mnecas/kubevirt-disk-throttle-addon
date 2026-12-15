package hook

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/beevik/etree"
)

const (
	Annotation      = "addon.kubevirt.io/disk-throttle"
	groupPrefix     = "kvth-"
	userAliasPrefix = "ua-"
)

type Limits struct {
	TotalIopsSec  *uint64 `json:"totalIopsSec,omitempty"`
	ReadIopsSec   *uint64 `json:"readIopsSec,omitempty"`
	WriteIopsSec  *uint64 `json:"writeIopsSec,omitempty"`
	TotalBytesSec *uint64 `json:"totalBytesSec,omitempty"`
	ReadBytesSec  *uint64 `json:"readBytesSec,omitempty"`
	WriteBytesSec *uint64 `json:"writeBytesSec,omitempty"`

	// Burst ceiling (bytes/ops per second). Same fields as libvirt <iotune>/<throttlegroup>.
	TotalIopsSecMax  *uint64 `json:"totalIopsSecMax,omitempty"`
	ReadIopsSecMax   *uint64 `json:"readIopsSecMax,omitempty"`
	WriteIopsSecMax  *uint64 `json:"writeIopsSecMax,omitempty"`
	TotalBytesSecMax *uint64 `json:"totalBytesSecMax,omitempty"`
	ReadBytesSecMax  *uint64 `json:"readBytesSecMax,omitempty"`
	WriteBytesSecMax *uint64 `json:"writeBytesSecMax,omitempty"`

	// Burst window length in seconds.
	TotalIopsSecMaxLength  *uint64 `json:"totalIopsSecMaxLength,omitempty"`
	ReadIopsSecMaxLength   *uint64 `json:"readIopsSecMaxLength,omitempty"`
	WriteIopsSecMaxLength  *uint64 `json:"writeIopsSecMaxLength,omitempty"`
	TotalBytesSecMaxLength *uint64 `json:"totalBytesSecMaxLength,omitempty"`
	ReadBytesSecMaxLength  *uint64 `json:"readBytesSecMaxLength,omitempty"`
	WriteBytesSecMaxLength *uint64 `json:"writeBytesSecMaxLength,omitempty"`

	SizeIopsSec *uint64 `json:"sizeIopsSec,omitempty"`
}

// Spec is the resolved annotation: {"groups":{...},"disks":{...}}.
type Spec struct {
	Groups map[string]Limits `json:"groups,omitempty"`
	Disks  map[string]string `json:"disks,omitempty"`
}

// ParseUser reads gold or {"*":"gold","datadisk":"fast"}.
func ParseUser(raw string) (map[string]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("invalid disk throttle annotation: empty value")
	}
	if !strings.HasPrefix(raw, "{") {
		return map[string]string{"*": raw}, nil
	}
	var disks map[string]string
	if err := json.Unmarshal([]byte(raw), &disks); err != nil {
		return nil, fmt.Errorf("invalid disk throttle annotation: %w", err)
	}
	if len(disks) == 0 {
		return nil, fmt.Errorf("invalid disk throttle annotation: empty map")
	}
	return disks, nil
}

// ParseResolved reads the webhook-written {"groups":{...},"disks":{...}}.
func ParseResolved(raw string) (*Spec, error) {
	var spec Spec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return nil, fmt.Errorf("invalid disk throttle annotation: %w", err)
	}
	if len(spec.Groups) == 0 || len(spec.Disks) == 0 {
		return nil, fmt.Errorf("disk throttle annotation was not resolved")
	}
	return &spec, nil
}

func ParseLimits(name, raw string) (Limits, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var limits Limits
	if err := dec.Decode(&limits); err != nil {
		return Limits{}, fmt.Errorf("invalid disk throttle policy %q: %w", name, err)
	}
	vals := []*uint64{
		limits.TotalIopsSec, limits.ReadIopsSec, limits.WriteIopsSec,
		limits.TotalBytesSec, limits.ReadBytesSec, limits.WriteBytesSec,
		limits.TotalIopsSecMax, limits.ReadIopsSecMax, limits.WriteIopsSecMax,
		limits.TotalBytesSecMax, limits.ReadBytesSecMax, limits.WriteBytesSecMax,
		limits.TotalIopsSecMaxLength, limits.ReadIopsSecMaxLength, limits.WriteIopsSecMaxLength,
		limits.TotalBytesSecMaxLength, limits.ReadBytesSecMaxLength, limits.WriteBytesSecMaxLength,
		limits.SizeIopsSec,
	}
	sustained := false
	for _, v := range vals[:6] {
		if v != nil {
			sustained = true
			break
		}
	}
	for _, v := range vals {
		if v == nil {
			continue
		}
		if *v == 0 {
			return Limits{}, fmt.Errorf("invalid disk throttle policy %q: limit must be greater than zero", name)
		}
	}
	if !sustained {
		return Limits{}, fmt.Errorf("invalid disk throttle policy %q: has no sustained limits", name)
	}
	if limits.TotalIopsSec != nil && (limits.ReadIopsSec != nil || limits.WriteIopsSec != nil) {
		return Limits{}, fmt.Errorf("invalid disk throttle policy %q: totalIopsSec conflicts with read/write iops", name)
	}
	if limits.TotalBytesSec != nil && (limits.ReadBytesSec != nil || limits.WriteBytesSec != nil) {
		return Limits{}, fmt.Errorf("invalid disk throttle policy %q: totalBytesSec conflicts with read/write bytes", name)
	}
	if limits.TotalIopsSecMax != nil && (limits.ReadIopsSecMax != nil || limits.WriteIopsSecMax != nil) {
		return Limits{}, fmt.Errorf("invalid disk throttle policy %q: totalIopsSecMax conflicts with read/write iops max", name)
	}
	if limits.TotalBytesSecMax != nil && (limits.ReadBytesSecMax != nil || limits.WriteBytesSecMax != nil) {
		return Limits{}, fmt.Errorf("invalid disk throttle policy %q: totalBytesSecMax conflicts with read/write bytes max", name)
	}
	if limits.TotalIopsSecMaxLength != nil && (limits.ReadIopsSecMaxLength != nil || limits.WriteIopsSecMaxLength != nil) {
		return Limits{}, fmt.Errorf("invalid disk throttle policy %q: totalIopsSecMaxLength conflicts with read/write iops max length", name)
	}
	if limits.TotalBytesSecMaxLength != nil && (limits.ReadBytesSecMaxLength != nil || limits.WriteBytesSecMaxLength != nil) {
		return Limits{}, fmt.Errorf("invalid disk throttle policy %q: totalBytesSecMaxLength conflicts with read/write bytes max length", name)
	}
	return limits, nil
}

func SetThrottleGroups(domainXML []byte, spec *Spec) ([]byte, error) {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(domainXML); err != nil {
		return nil, fmt.Errorf("failed to parse domain XML: %w", err)
	}
	domain := doc.Root()
	if domain == nil || domain.Tag != "domain" {
		return nil, fmt.Errorf("xml root is not domain")
	}

	// Drop previous kvth-* groups/filters so redefine is idempotent.
	for _, container := range domain.SelectElements("throttlegroups") {
		for _, group := range append([]*etree.Element{}, container.SelectElements("throttlegroup")...) {
			nameEl := group.SelectElement("group_name")
			if nameEl != nil && strings.HasPrefix(strings.TrimSpace(nameEl.Text()), groupPrefix) {
				container.RemoveChild(group)
			}
		}
		if len(container.SelectElements("throttlegroup")) == 0 {
			domain.RemoveChild(container)
		}
	}

	groupsEl := domain.SelectElement("throttlegroups")
	if groupsEl == nil {
		groupsEl = etree.NewElement("throttlegroups")
		if devices := domain.SelectElement("devices"); devices != nil {
			for i, c := range domain.Child {
				if el, ok := c.(*etree.Element); ok && el == devices {
					domain.InsertChildAt(i, groupsEl)
					break
				}
			}
		} else {
			domain.AddChild(groupsEl)
		}
	}

	addLimit := func(group *etree.Element, tag string, v *uint64) {
		if v == nil {
			return
		}
		el := etree.NewElement(tag)
		el.SetText(strconv.FormatUint(*v, 10))
		group.AddChild(el)
	}
	for name, limits := range spec.Groups {
		group := etree.NewElement("throttlegroup")
		nameEl := etree.NewElement("group_name")
		nameEl.SetText(groupPrefix + name)
		group.AddChild(nameEl)
		addLimit(group, "total_iops_sec", limits.TotalIopsSec)
		addLimit(group, "read_iops_sec", limits.ReadIopsSec)
		addLimit(group, "write_iops_sec", limits.WriteIopsSec)
		addLimit(group, "total_bytes_sec", limits.TotalBytesSec)
		addLimit(group, "read_bytes_sec", limits.ReadBytesSec)
		addLimit(group, "write_bytes_sec", limits.WriteBytesSec)
		addLimit(group, "total_iops_sec_max", limits.TotalIopsSecMax)
		addLimit(group, "read_iops_sec_max", limits.ReadIopsSecMax)
		addLimit(group, "write_iops_sec_max", limits.WriteIopsSecMax)
		addLimit(group, "total_bytes_sec_max", limits.TotalBytesSecMax)
		addLimit(group, "read_bytes_sec_max", limits.ReadBytesSecMax)
		addLimit(group, "write_bytes_sec_max", limits.WriteBytesSecMax)
		addLimit(group, "size_iops_sec", limits.SizeIopsSec)
		addLimit(group, "total_iops_sec_max_length", limits.TotalIopsSecMaxLength)
		addLimit(group, "read_iops_sec_max_length", limits.ReadIopsSecMaxLength)
		addLimit(group, "write_iops_sec_max_length", limits.WriteIopsSecMaxLength)
		addLimit(group, "total_bytes_sec_max_length", limits.TotalBytesSecMaxLength)
		addLimit(group, "read_bytes_sec_max_length", limits.ReadBytesSecMaxLength)
		addLimit(group, "write_bytes_sec_max_length", limits.WriteBytesSecMaxLength)
		groupsEl.AddChild(group)
	}

	for _, disk := range domain.FindElements("./devices/disk") {
		for _, container := range disk.SelectElements("throttlefilters") {
			for _, filter := range append([]*etree.Element{}, container.SelectElements("throttlefilter")...) {
				if strings.HasPrefix(filter.SelectAttrValue("group", ""), groupPrefix) {
					container.RemoveChild(filter)
				}
			}
			if len(container.SelectElements("throttlefilter")) == 0 {
				disk.RemoveChild(container)
			}
		}

		device := disk.SelectAttrValue("device", "disk")
		if (device != "disk" && device != "lun") || disk.SelectElement("iotune") != nil {
			continue
		}

		diskName := ""
		if alias := disk.SelectElement("alias"); alias != nil {
			if name := alias.SelectAttrValue("name", ""); strings.HasPrefix(name, userAliasPrefix) {
				diskName = name[len(userAliasPrefix):]
			}
		}

		policy := ""
		if diskName != "" {
			policy = spec.Disks[diskName]
		}
		if policy == "" {
			policy = spec.Disks["*"]
		}
		if policy == "" {
			continue
		}

		filters := disk.SelectElement("throttlefilters")
		if filters == nil {
			filters = etree.NewElement("throttlefilters")
			disk.AddChild(filters)
		}
		filter := etree.NewElement("throttlefilter")
		filter.CreateAttr("group", groupPrefix+policy)
		filters.AddChild(filter)
	}

	doc.Indent(2)
	out, err := doc.WriteToBytes()
	if err != nil {
		return nil, fmt.Errorf("failed to serialize domain XML: %w", err)
	}
	return out, nil
}
