package manifest_test

import (
	"errors"

	fakesys "github.com/cloudfoundry/bosh-utils/system/fakes"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	. "github.com/cloudfoundry/bosh-cli/v7/release/job/manifest"
)

var _ = Describe("NewManifestFromPath", func() {
	var (
		fs *fakesys.FakeFileSystem
	)

	BeforeEach(func() {
		fs = fakesys.NewFakeFileSystem()
	})

	It("parses job manifest successfully", func() {
		contents := `---
name: name

templates:
  src.yml: dst.yml

packages:
- pkg1
- pkg2

properties:
  prop1:
    description: prop1-desc
    default: 1
  prop1.prop2:
    description: prop2-desc
    default: prop2-default
`

		err := fs.WriteFileString("/path", contents)
		Expect(err).ToNot(HaveOccurred())

		manifest, err := NewManifestFromPath("/path", fs)
		Expect(err).ToNot(HaveOccurred())
		Expect(manifest).To(Equal(Manifest{
			Name: "name",

			Templates: map[string]string{"src.yml": "dst.yml"},

			Packages: []string{"pkg1", "pkg2"},

			Properties: map[string]PropertyDefinition{
				"prop1": PropertyDefinition{
					Description: "prop1-desc",
					Default:     1,
				},
				"prop1.prop2": PropertyDefinition{
					Description: "prop2-desc",
					Default:     "prop2-default",
				},
			},
			SchemaVersion: "1.0",
			Supervisor:    "monit",
		}))
	})

	It("returns error if manifest is not valid yaml", func() {
		err := fs.WriteFileString("/path", "-")
		Expect(err).ToNot(HaveOccurred())

		_, err = NewManifestFromPath("/path", fs)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("line 1"))
	})

	It("returns error if manifest cannot be read", func() {
		err := fs.WriteFileString("/path", "-")
		Expect(err).ToNot(HaveOccurred())
		fs.ReadFileError = errors.New("fake-err")

		_, err = NewManifestFromPath("/path", fs)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("fake-err"))
	})

	Describe("versioned job metadata", func() {
		It("normalizes the supported schema version and defaults the supervisor", func() {
			Expect(fs.WriteFileString("/path", "name: job\nschema_version: 2\n")).To(Succeed())

			manifest, err := NewManifestFromPath("/path", fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(manifest.SchemaVersion).To(Equal("2.0"))
			Expect(manifest.HasSchemaVersion).To(BeTrue())
			Expect(manifest.Supervisor).To(Equal("bpm"))
		})

		It("preserves quoted minor versions as text", func() {
			Expect(fs.WriteFileString("/path", "name: job\nschema_version: '2.0'\nsupervisor: none\nstarts_after: [db, cache]\n")).To(Succeed())

			manifest, err := NewManifestFromPath("/path", fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(manifest.SchemaVersion).To(Equal("2.0"))
			Expect(manifest.Supervisor).To(Equal("none"))
			Expect(manifest.StartsAfter).To(Equal([]string{"db", "cache"}))
		})

		It("defaults absent schema versions to monit format", func() {
			Expect(fs.WriteFileString("/path", "name: job\n")).To(Succeed())

			manifest, err := NewManifestFromPath("/path", fs)
			Expect(err).NotTo(HaveOccurred())
			Expect(manifest.SchemaVersion).To(Equal("1.0"))
			Expect(manifest.HasSchemaVersion).To(BeFalse())
			Expect(manifest.Supervisor).To(Equal("monit"))
		})

		DescribeTable("rejects invalid schema versions",
			func(version string) {
				Expect(fs.WriteFileString("/path", "name: job\nschema_version: "+version+"\n")).To(Succeed())
				_, err := NewManifestFromPath("/path", fs)
				Expect(err).To(HaveOccurred())
			},
			Entry("unquoted decimal", "2.10"),
			Entry("quoted integer", `"2"`),
			Entry("unsupported version", `"2.11"`),
			Entry("newer minor with trailing zero", `"2.10"`),
		)

		It("asks authors to quote unquoted decimal versions", func() {
			Expect(fs.WriteFileString("/path", "name: job\nschema_version: 2.10\n")).To(Succeed())
			_, err := NewManifestFromPath("/path", fs)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("add quotes"))
		})

		It("rejects a quoted minor version newer than the supported version", func() {
			Expect(fs.WriteFileString("/path", "name: job\nschema_version: \"2.10\"\n")).To(Succeed())
			_, err := NewManifestFromPath("/path", fs)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("unsupported schema_version '2.10'"))
		})

		It("rejects schema version components that overflow integers", func() {
			Expect(fs.WriteFileString("/path", "name: job\nschema_version: \"18446744073709551616.0\"\n")).To(Succeed())

			_, err := NewManifestFromPath("/path", fs)
			Expect(err).To(HaveOccurred())
		})

		It("rejects unknown supervisors", func() {
			Expect(fs.WriteFileString("/path", "name: job\nsupervisor: unknown\n")).To(Succeed())
			_, err := NewManifestFromPath("/path", fs)
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("supervisor"))
		})
	})
})
