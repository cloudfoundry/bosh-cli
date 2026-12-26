package job_test

import (
	"errors"
	"path/filepath"

	fakesys "github.com/cloudfoundry/bosh-utils/system/fakes"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	. "github.com/cloudfoundry/bosh-cli/v7/release/job"
	. "github.com/cloudfoundry/bosh-cli/v7/release/resource"
	fakeres "github.com/cloudfoundry/bosh-cli/v7/release/resource/resourcefakes"
)

var _ = Describe("DirReaderImpl", func() {
	var (
		collectedFiles          []File
		collectedPrepFiles      []File
		collectedChunks         []string
		collectedFollowSymlinks bool
		archive                 *fakeres.FakeArchive
		fs                      *fakesys.FakeFileSystem
		reader                  DirReaderImpl
	)

	BeforeEach(func() {
		archive = &fakeres.FakeArchive{}
		archiveFactory := func(args ArchiveFactoryArgs) Archive {
			collectedFiles = args.Files
			collectedPrepFiles = args.PrepFiles
			collectedChunks = args.Chunks
			collectedFollowSymlinks = args.FollowSymlinks
			return archive
		}
		fs = fakesys.NewFakeFileSystem()
		reader = NewDirReaderImpl(archiveFactory, fs)
	})

	Describe("Read", func() {
		It("keeps v1 job fingerprint inputs unchanged", func() {
			err := fs.WriteFileString(filepath.Join("/", "my-job", "spec"), `---
name: my-job
templates: {src: dst}
packages: [pkg]
properties:
  prop:
    description: prop-desc
    default: prop-default
`)
			Expect(err).ToNot(HaveOccurred())

			err = fs.WriteFileString(filepath.Join("/", "my-job", "monit"), "monit-content")
			Expect(err).ToNot(HaveOccurred())
			err = fs.WriteFileString(filepath.Join("/", "my-job", "properties_schema.json"), "properties-schema-content")
			Expect(err).ToNot(HaveOccurred())

			err = fs.WriteFileString(filepath.Join("/", "my-job", "templates", "src"), "tpl-content")
			Expect(err).ToNot(HaveOccurred())

			archive.FingerprintReturns("fp", nil)

			expectedJob := NewJob(NewResource("my-job", "fp", archive))
			expectedJob.PackageNames = []string{"pkg"} // only expect pkg names
			expectedJob.SchemaVersion = "1.0"
			expectedJob.HasSchemaVersion = false
			expectedJob.Supervisor = "monit"

			job, err := reader.Read(filepath.Join("/", "my-job"))
			Expect(err).NotTo(HaveOccurred())
			Expect(job).To(Equal(expectedJob))
			Expect(job.Fingerprint()).To(Equal("fp"))

			Expect(collectedFiles).To(Equal([]File{
				{Path: filepath.Join("/", "my-job", "spec"), DirPath: filepath.Join("/", "my-job"), RelativePath: "job.MF"},
				{Path: filepath.Join("/", "my-job", "monit"), DirPath: filepath.Join("/", "my-job"), RelativePath: "monit"},
				{Path: filepath.Join("/", "my-job", "properties_schema.json"), DirPath: filepath.Join("/", "my-job"), RelativePath: "properties_schema.json"},
				{Path: filepath.Join("/", "my-job", "templates", "src"), DirPath: filepath.Join("/", "my-job"), RelativePath: filepath.Join("templates", "src")},
			}))

			Expect(collectedPrepFiles).To(BeEmpty())
			Expect(collectedChunks).To(BeEmpty())
			Expect(collectedFollowSymlinks).To(BeTrue())
		})

		It("returns a job with the details without monit file", func() {
			err := fs.WriteFileString(filepath.Join("/", "my-job", "spec"), "---\nname: my-job\nschema_version: \"2.0\"\nsupervisor: none")
			Expect(err).ToNot(HaveOccurred())

			archive.FingerprintReturns("fp", nil)

			job, err := reader.Read(filepath.Join("/", "my-job"))
			Expect(err).NotTo(HaveOccurred())
			expectedJob := NewJob(NewResource("my-job", "fp", archive))
			expectedJob.SchemaVersion = "2.0"
			expectedJob.HasSchemaVersion = true
			expectedJob.Supervisor = "none"
			Expect(job).To(Equal(expectedJob))

			Expect(collectedFiles).To(Equal([]File{
				{Path: filepath.Join("/", "my-job", "spec"), DirPath: filepath.Join("/", "my-job"), RelativePath: "job.MF"},
			}))

			Expect(collectedPrepFiles).To(BeEmpty())
			Expect(collectedChunks).To(BeEmpty())
		})

		It("reads a bpm-only job", func() {
			Expect(fs.WriteFileString("/my-job/spec", `name: my-job
schema_version: "2.0"
supervisor: bpm
templates: {bpm.yml.erb: config/bpm.yml}
`)).To(Succeed())
			Expect(fs.WriteFileString("/my-job/templates/bpm.yml.erb", "bpm-content")).To(Succeed())
			archive.FingerprintReturns("fp", nil)

			job, err := reader.Read("/my-job")
			Expect(err).NotTo(HaveOccurred())
			Expect(job.Supervisor).To(Equal("bpm"))
			Expect(job.SchemaVersion).To(Equal("2.0"))
			Expect(collectedFiles).NotTo(ContainElement(HaveField("RelativePath", "monit")))
		})

		It("normalizes bpm template destinations before validation", func() {
			Expect(fs.WriteFileString("/my-job/spec", `name: my-job
schema_version: "2.0"
supervisor: bpm
templates: {bpm.yml.erb: ./config/bpm.yml}
`)).To(Succeed())
			archive.FingerprintReturns("fp", nil)

			_, err := reader.Read("/my-job")
			Expect(err).NotTo(HaveOccurred())
		})

		It("rejects normalized bin/run bpm template destinations", func() {
			Expect(fs.WriteFileString("/my-job/spec", `name: my-job
schema_version: "2.0"
supervisor: bpm
templates: {bpm.yml.erb: config/bpm.yml, run.erb: ./bin/run}
`)).To(Succeed())

			_, err := reader.Read("/my-job")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("bin/run"))
		})

		It("reads a dual-format job", func() {
			Expect(fs.WriteFileString("/my-job/spec", `name: my-job
schema_version: "2.0"
supervisor: bpm
templates: {bpm.yml.erb: config/bpm.yml}
`)).To(Succeed())
			Expect(fs.WriteFileString("/my-job/monit", "legacy-monit")).To(Succeed())
			Expect(fs.WriteFileString("/my-job/templates/bpm.yml.erb", "bpm-content")).To(Succeed())
			archive.FingerprintReturns("fp", nil)

			_, err := reader.Read("/my-job")
			Expect(err).NotTo(HaveOccurred())
			Expect(collectedFiles).To(ContainElement(HaveField("RelativePath", "monit")))
			Expect(collectedFiles).To(ContainElement(HaveField("RelativePath", filepath.Join("templates", "bpm.yml.erb"))))
		})

		It("requires a bpm config template for bpm supervision", func() {
			Expect(fs.WriteFileString("/my-job/spec", "name: my-job\nschema_version: \"2.0\"\nsupervisor: bpm\n")).To(Succeed())
			_, err := reader.Read("/my-job")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("config/bpm.yml"))
		})

		It("rejects bpm supervision when the job has a bin/run template", func() {
			Expect(fs.WriteFileString("/my-job/spec", `name: my-job
schema_version: "2.0"
supervisor: bpm
templates: {bpm.yml.erb: config/bpm.yml, run.erb: bin/run}
`)).To(Succeed())
			_, err := reader.Read("/my-job")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("bin/run"))
		})

		It("tolerates a missing monit file for v1 jobs, as before", func() {
			Expect(fs.WriteFileString("/my-job/spec", "name: my-job\n")).To(Succeed())
			archive.FingerprintReturns("fp", nil)
			job, err := reader.Read("/my-job")
			Expect(err).NotTo(HaveOccurred())
			Expect(job.Supervisor).To(Equal("monit"))
			Expect(job.HasSchemaVersion).To(BeFalse())
		})

		It("requires monit for v2 jobs with supervisor: monit", func() {
			Expect(fs.WriteFileString("/my-job/spec", "name: my-job\nschema_version: \"2.0\"\nsupervisor: monit\n")).To(Succeed())
			_, err := reader.Read("/my-job")
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("missing monit"))
		})

		It("returns error if spec file is not valid", func() {
			err := fs.WriteFileString(filepath.Join("/", "my-job", "spec"), `-`)
			Expect(err).ToNot(HaveOccurred())

			_, err = reader.Read(filepath.Join("/", "my-job"))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Collecting job files"))
		})

		It("returns error if fingerprinting fails", func() {
			err := fs.WriteFileString(filepath.Join("/", "my-job", "spec"), "---\nname: my-job")
			Expect(err).ToNot(HaveOccurred())
			err = fs.WriteFileString(filepath.Join("/", "my-job", "monit"), "monit-content")
			Expect(err).ToNot(HaveOccurred())

			archive.FingerprintReturns("", errors.New("fake-err"))

			_, err = reader.Read(filepath.Join("/", "my-job"))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("fake-err"))
		})

		It("returns error if directory name does not match the job name in spec file", func() {
			err := fs.WriteFileString(filepath.Join("/", "my-job-name", "spec"), `---
name: other-job-name
templates: {src: dst}
packages: [pkg]
properties:
  prop:
    description: prop-desc
    default: prop-default
`)
			Expect(err).ToNot(HaveOccurred())

			err = fs.WriteFileString(filepath.Join("/", "my-job-name", "monit"), "monit-content")
			Expect(err).ToNot(HaveOccurred())
			err = fs.WriteFileString(filepath.Join("/", "my-job-name", "templates", "src"), "tpl-content")
			Expect(err).ToNot(HaveOccurred())

			_, err = reader.Read(filepath.Join("/", "my-job-name"))
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("Job directory 'my-job-name' does not match job name 'other-job-name' in spec"))
		})
	})
})
