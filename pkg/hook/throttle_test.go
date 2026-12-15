package hook

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const testDomainXML = `<domain type='kvm'>
  <name>test-vm</name>
  <devices>
    <disk type='file' device='disk'>
      <target dev='vda' bus='virtio'/>
      <alias name='ua-rootdisk'/>
    </disk>
    <disk type='block' device='disk'>
      <target dev='vdb' bus='scsi'/>
      <alias name='ua-datadisk'/>
    </disk>
    <disk type='file' device='cdrom'>
      <target dev='sda' bus='sata'/>
      <alias name='ua-cloudinit'/>
    </disk>
  </devices>
</domain>`

var _ = Describe("disk throttle", func() {
	It("parses user and resolved forms", func() {
		disks, err := ParseUser(`gold`)
		Expect(err).NotTo(HaveOccurred())
		Expect(disks).To(Equal(map[string]string{"*": "gold"}))

		disks, err = ParseUser(`{"*":"gold","datadisk":"fast"}`)
		Expect(err).NotTo(HaveOccurred())
		Expect(disks["datadisk"]).To(Equal("fast"))

		spec, err := ParseResolved(`{"groups":{"gold":{"totalIopsSec":5}},"disks":{"*":"gold"}}`)
		Expect(err).NotTo(HaveOccurred())
		Expect(spec.Disks["*"]).To(Equal("gold"))
	})

	It("writes one filter per disk", func() {
		spec := &Spec{
			Groups: map[string]Limits{
				"gold": {TotalIopsSec: uint64Ptr(5000)},
				"fast": {ReadIopsSec: uint64Ptr(1000)},
			},
			Disks: map[string]string{"*": "gold", "datadisk": "fast"},
		}

		out, err := SetThrottleGroups([]byte(testDomainXML), spec)
		Expect(err).NotTo(HaveOccurred())
		s := string(out)

		Expect(s).To(ContainSubstring("<group_name>kvth-gold</group_name>"))
		Expect(s).To(ContainSubstring(`group="kvth-gold"`))
		Expect(s).To(ContainSubstring(`group="kvth-fast"`))
		Expect(strings.Count(s, `group="kvth-fast"`)).To(Equal(1))

		cdromStart := strings.Index(s, `device="cdrom"`)
		cdromEnd := strings.Index(s[cdromStart:], "</disk>")
		Expect(s[cdromStart : cdromStart+cdromEnd]).NotTo(ContainSubstring("throttlefilter"))
	})

	It("parses and emits burst fields", func() {
		limits, err := ParseLimits("burst", `{"totalBytesSec":1048576,"totalBytesSecMax":10485760,"totalBytesSecMaxLength":2}`)
		Expect(err).NotTo(HaveOccurred())
		Expect(*limits.TotalBytesSecMax).To(Equal(uint64(10485760)))
		Expect(*limits.TotalBytesSecMaxLength).To(Equal(uint64(2)))

		_, err = ParseLimits("bad", `{"totalBytesSec":1048576,"totalBytesSecMax":0}`)
		Expect(err).To(HaveOccurred())
		_, err = ParseLimits("bad", `{"totalBytesSecMax":10485760}`)
		Expect(err).To(HaveOccurred())
		_, err = ParseLimits("bad", `{"totalBytesSec":1,"totalBytesSecMax":2,"readBytesSecMax":3}`)
		Expect(err).To(HaveOccurred())

		spec := &Spec{
			Groups: map[string]Limits{
				"burst": {
					TotalBytesSec:          uint64Ptr(1048576),
					TotalBytesSecMax:       uint64Ptr(10485760),
					TotalBytesSecMaxLength: uint64Ptr(2),
					TotalIopsSec:           uint64Ptr(50),
					TotalIopsSecMax:        uint64Ptr(500),
					TotalIopsSecMaxLength:  uint64Ptr(1),
				},
			},
			Disks: map[string]string{"*": "burst"},
		}
		out, err := SetThrottleGroups([]byte(testDomainXML), spec)
		Expect(err).NotTo(HaveOccurred())
		s := string(out)
		Expect(s).To(ContainSubstring("<total_bytes_sec_max>10485760</total_bytes_sec_max>"))
		Expect(s).To(ContainSubstring("<total_bytes_sec_max_length>2</total_bytes_sec_max_length>"))
		Expect(s).To(ContainSubstring("<total_iops_sec_max>500</total_iops_sec_max>"))
		Expect(s).To(ContainSubstring("<total_iops_sec_max_length>1</total_iops_sec_max_length>"))
	})
})

func uint64Ptr(v uint64) *uint64 { return &v }
