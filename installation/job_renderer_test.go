package installation_test

import (
	fakeboshblob "github.com/cloudfoundry/bosh-utils/blobstore/blobstorefakes"
	boshcrypto "github.com/cloudfoundry/bosh-utils/crypto"
	fakeboshcmd "github.com/cloudfoundry/bosh-utils/fileutil/fakes"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	biproperty "github.com/cloudfoundry/bosh-utils/property"
	fakeboshsys "github.com/cloudfoundry/bosh-utils/system/fakes"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/cloudfoundry/bosh-cli/v7/installation"
	biinstallmanifest "github.com/cloudfoundry/bosh-cli/v7/installation/manifest"
	bireljob "github.com/cloudfoundry/bosh-cli/v7/release/job"
	birelpkg "github.com/cloudfoundry/bosh-cli/v7/release/pkg"
	. "github.com/cloudfoundry/bosh-cli/v7/release/resource"
	bitemplate "github.com/cloudfoundry/bosh-cli/v7/templatescompiler"
	"github.com/cloudfoundry/bosh-cli/v7/templatescompiler/templatescompilerfakes"
	fakebiui "github.com/cloudfoundry/bosh-cli/v7/ui/fakes"
)

var _ = Describe("JobRenderer", func() {
	var (
		mockJobListRenderer *templatescompilerfakes.FakeJobListRenderer
		fakeCompressor      *fakeboshcmd.FakeCompressor
		fakeBlobstore       *fakeboshblob.FakeDigestBlobstore

		fs *fakeboshsys.FakeFileSystem

		logger boshlog.Logger

		renderer installation.JobRenderer

		releaseJob  bireljob.Job
		releaseJobs []bireljob.Job

		manifest  biinstallmanifest.Manifest
		fakeStage *fakebiui.FakeStage

		renderedJobList bitemplate.RenderedJobList
	)

	BeforeEach(func() {
		mockJobListRenderer = &templatescompilerfakes.FakeJobListRenderer{}
		fakeCompressor = fakeboshcmd.NewFakeCompressor()
		fakeBlobstore = &fakeboshblob.FakeDigestBlobstore{}

		fs = fakeboshsys.NewFakeFileSystem()

		logger = boshlog.NewLogger(boshlog.LevelNone)

		fakeStage = fakebiui.NewFakeStage()

		manifest = biinstallmanifest.Manifest{
			Name: "fake-installation-name",
			Templates: []biinstallmanifest.ReleaseJobRef{
				{Name: "fake-cpi-job-name", Release: "fake-cpi-release-name"},
			},
			Properties: biproperty.Map{
				"fake-installation-property": "fake-installation-property-value",
			},
		}

		pkg1 := birelpkg.NewPackage(NewResource("pkg1-name", "pkg1-fp", nil), nil)
		pkg2 := birelpkg.NewPackage(NewResource("pkg2-name", "pkg2-fp", nil), []string{"pkg1-name"})
		err := pkg2.AttachDependencies([]*birelpkg.Package{pkg1})
		Expect(err).ToNot(HaveOccurred())

		job := bireljob.NewJob(NewResource("cpi", "fake-release-job-fingerprint", nil))
		job.PackageNames = []string{"pkg2-name"}
		err = job.AttachPackages([]*birelpkg.Package{pkg2})
		Expect(err).ToNot(HaveOccurred())

		releaseJob = *job
		releaseJobs = []bireljob.Job{*job}
	})

	JustBeforeEach(func() {
		renderer = installation.NewJobRenderer(
			mockJobListRenderer,
			fakeCompressor,
			fakeBlobstore,
		)

		renderedJobList = bitemplate.NewRenderedJobList()
		renderedJobList.Add(bitemplate.NewRenderedJob(releaseJob, "/fake-rendered-job-cpi", fs, logger))

		mockJobListRenderer.RenderReturns(renderedJobList, nil)

		fakeCompressor.CompressFilesInDirTarballPath = "/fake-rendered-job-tarball-cpi.tgz"
		multiDigest := boshcrypto.MustParseMultipleDigest("fakerenderedjobtarballsha1cpi")
		fakeBlobstore.CreateReturns("fake-rendered-job-tarball-blobstore-id-cpi", multiDigest, nil)
	})

	Describe("RenderAndUploadFrom", func() {
		It("logs compile & render stages", func() {
			_, err := renderer.RenderAndUploadFrom(manifest, releaseJobs, fakeStage)
			Expect(err).ToNot(HaveOccurred())

			Expect(fakeStage.PerformCalls).To(Equal([]*fakebiui.PerformCall{
				// compile stages not produced by mockDependencyCompiler
				{Name: "Rendering job templates"},
			}))

			Expect(mockJobListRenderer.RenderCallCount()).To(Equal(1))
			actualReleaseJobs, actualReleaseJobProperties, actualJobProperties, actualGlobalProperties, actualDeploymentName, actualAddress, _ := mockJobListRenderer.RenderArgsForCall(0)
			Expect(actualReleaseJobs).To(Equal(releaseJobs))
			Expect(actualReleaseJobProperties).To(Equal(map[string]*biproperty.Map{}))
			Expect(actualJobProperties).To(Equal(manifest.Properties))
			Expect(actualGlobalProperties).To(Equal(biproperty.Map{}))
			Expect(actualDeploymentName).To(Equal(manifest.Name))
			Expect(actualAddress).To(Equal(""))
		})

		It("compresses and uploads the rendered cpi job, deleting the local tarball afterward", func() {
			_, err := renderer.RenderAndUploadFrom(manifest, releaseJobs, fakeStage)
			Expect(err).ToNot(HaveOccurred())

			Expect(fakeCompressor.CompressFilesInDirDir).To(Equal("/fake-rendered-job-cpi"))
			Expect(fakeBlobstore.CreateArgsForCall(0)).To(Equal("/fake-rendered-job-tarball-cpi.tgz"))
			Expect(fakeCompressor.CleanUpTarballPath).To(Equal("/fake-rendered-job-tarball-cpi.tgz"))
		})

		It("returns rendered job refs", func() {
			jobs, err := renderer.RenderAndUploadFrom(manifest, releaseJobs, fakeStage)
			Expect(err).ToNot(HaveOccurred())

			Expect(jobs).To(Equal([]installation.RenderedJobRef{
				installation.NewRenderedJobRef("cpi", "fake-release-job-fingerprint", "fake-rendered-job-tarball-blobstore-id-cpi", "fakerenderedjobtarballsha1cpi"),
			}))
		})

		Context("when the release job declares a schema version", func() {
			BeforeEach(func() {
				releaseJob.SchemaVersion = "2.0"
				releaseJob.HasSchemaVersion = true
				releaseJob.Supervisor = "bpm"
				releaseJob.StartsAfter = []string{"database"}
			})

			It("carries job metadata in the rendered job reference", func() {
				jobs, err := renderer.RenderAndUploadFrom(manifest, releaseJobs, fakeStage)
				Expect(err).NotTo(HaveOccurred())
				Expect(jobs[0].SchemaVersion).To(Equal("2.0"))
				Expect(jobs[0].Supervisor).To(Equal("bpm"))
				Expect(jobs[0].StartsAfter).To(Equal([]string{"database"}))
			})
		})

		It("cleans up the rendered jobs from the installation directory", func() {
			_, err := renderer.RenderAndUploadFrom(manifest, releaseJobs, fakeStage)
			Expect(err).ToNot(HaveOccurred())

			Expect(renderedJobList.All()).To(BeEmpty())
		})
	})
})
