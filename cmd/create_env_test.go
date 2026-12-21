package cmd_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"

	"github.com/cloudfoundry/bosh-agent/v2/agentpassword"
	bosherr "github.com/cloudfoundry/bosh-utils/errors"
	boshlog "github.com/cloudfoundry/bosh-utils/logger"
	biproperty "github.com/cloudfoundry/bosh-utils/property"
	fakesys "github.com/cloudfoundry/bosh-utils/system/fakes"
	fakeuuid "github.com/cloudfoundry/bosh-utils/uuid/fakes"
	"github.com/cppforlife/go-patch/patch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"

	"github.com/cloudfoundry/bosh-cli/v7/agentclient/agentclientfakes"
	biblobstore "github.com/cloudfoundry/bosh-cli/v7/blobstore"
	"github.com/cloudfoundry/bosh-cli/v7/blobstore/blobstorefakes"
	bicloud "github.com/cloudfoundry/bosh-cli/v7/cloud"
	"github.com/cloudfoundry/bosh-cli/v7/cloud/cloudfakes"
	"github.com/cloudfoundry/bosh-cli/v7/cmd"
	"github.com/cloudfoundry/bosh-cli/v7/cmd/cmdfakes"
	"github.com/cloudfoundry/bosh-cli/v7/cmd/opts"
	biconfig "github.com/cloudfoundry/bosh-cli/v7/config"
	"github.com/cloudfoundry/bosh-cli/v7/config/configfakes"
	bicpirel "github.com/cloudfoundry/bosh-cli/v7/cpi/release"
	"github.com/cloudfoundry/bosh-cli/v7/deployment"
	"github.com/cloudfoundry/bosh-cli/v7/deployment/deploymentfakes"
	bideplmanifest "github.com/cloudfoundry/bosh-cli/v7/deployment/manifest"
	fakebideplmanifest "github.com/cloudfoundry/bosh-cli/v7/deployment/manifest/manifestfakes"
	bidepltpl "github.com/cloudfoundry/bosh-cli/v7/deployment/template"
	fakebidepltpl "github.com/cloudfoundry/bosh-cli/v7/deployment/template/templatefakes"
	bivm "github.com/cloudfoundry/bosh-cli/v7/deployment/vm"
	"github.com/cloudfoundry/bosh-cli/v7/deployment/vm/vmfakes"
	boshtpl "github.com/cloudfoundry/bosh-cli/v7/director/template"
	biinstall "github.com/cloudfoundry/bosh-cli/v7/installation"
	"github.com/cloudfoundry/bosh-cli/v7/installation/installationfakes"
	biinstallmanifest "github.com/cloudfoundry/bosh-cli/v7/installation/manifest"
	"github.com/cloudfoundry/bosh-cli/v7/installation/manifest/manifestfakes"
	bitarball "github.com/cloudfoundry/bosh-cli/v7/installation/tarball"
	boshrel "github.com/cloudfoundry/bosh-cli/v7/release"
	boshjob "github.com/cloudfoundry/bosh-cli/v7/release/job"
	birelmanifest "github.com/cloudfoundry/bosh-cli/v7/release/manifest"
	fakebirel "github.com/cloudfoundry/bosh-cli/v7/release/releasefakes"
	. "github.com/cloudfoundry/bosh-cli/v7/release/resource"
	birelsetmanifest "github.com/cloudfoundry/bosh-cli/v7/release/set/manifest"
	setmanifestfakes "github.com/cloudfoundry/bosh-cli/v7/release/set/manifest/manifestfakes"
	bistemcell "github.com/cloudfoundry/bosh-cli/v7/stemcell"
	"github.com/cloudfoundry/bosh-cli/v7/stemcell/stemcellfakes"
	boshui "github.com/cloudfoundry/bosh-cli/v7/ui"
	fakeui "github.com/cloudfoundry/bosh-cli/v7/ui/fakes"
)

var _ = Describe("CreateEnvCmd", func() {
	Describe("Run", func() {
		const (
			directorID = "generated-director-uuid"
			mbusURL    = "http://fake-mbus-user:fake-mbus-password@fake-mbus-endpoint"
		)

		var (
			command       *cmd.CreateEnvCmd
			fs            *fakesys.FakeFileSystem
			stdOut        *gbytes.Buffer
			stdErr        *gbytes.Buffer
			userInterface boshui.UI
			manifestSHA   string

			mockDeployer         *deploymentfakes.FakeDeployer
			mockInstaller        *installationfakes.FakeInstaller
			mockInstallerFactory *installationfakes.FakeInstallerFactory
			releaseReader        *fakebirel.FakeReader
			releaseManager       biinstall.ReleaseManager

			mockAgentClient        *agentclientfakes.FakeAgentClient
			mockAgentClientFactory *cmdfakes.FakeAgentClientFactory
			mockCloudFactory       *cloudfakes.FakeFactory
			mockCloud              *cloudfakes.FakeCloud

			cpiRelease *fakebirel.FakeRelease
			logger     boshlog.Logger

			mockBlobstoreFactory *blobstorefakes.FakeFactory
			mockBlobstore        *blobstorefakes.FakeBlobstore

			mockVMManagerFactory       *vmfakes.FakeManagerFactory
			fakeVMManager              *vmfakes.FakeManager
			fakeStemcellExtractor      *stemcellfakes.FakeExtractor
			mockStemcellManager        *stemcellfakes.FakeManager
			fakeStemcellManagerFactory *stemcellfakes.FakeManagerFactory

			fakeReleaseSetParser              *setmanifestfakes.FakeParser
			fakeInstallationParser            *manifestfakes.FakeParser
			fakeDeploymentParser              *fakebideplmanifest.FakeParser
			fakeDeploymentTemplateFactory     *fakebidepltpl.FakeDeploymentTemplateFactory
			mockLegacyDeploymentStateMigrator *configfakes.FakeLegacyDeploymentStateMigrator
			setupDeploymentStateService       biconfig.DeploymentStateService
			fakeDeploymentValidator           *fakebideplmanifest.FakeValidator

			fakeUUIDGenerator   *fakeuuid.FakeGenerator
			configUUIDGenerator *fakeuuid.FakeGenerator

			fakeStage *fakeui.FakeStage

			deploymentManifestPath string
			deploymentStatePath    string
			cpiReleaseTarballPath  string
			stemcellTarballPath    string
			stemcellApiVersion     int
			cpiApiVersion          int
			extractedStemcell      bistemcell.ExtractedStemcell

			releaseSetManifest     birelsetmanifest.Manifest
			template               bidepltpl.DeploymentTemplate
			boshDeploymentManifest bideplmanifest.Manifest
			installationManifest   biinstallmanifest.Manifest

			cloudStemcell bistemcell.CloudStemcell

			defaultCreateEnvOpts opts.CreateEnvOpts

			expectedSkipDrain bool

			expectedDeployError error
		)

		BeforeEach(func() {
			expectedDeployError = nil
			expectedSkipDrain = false
			logger = boshlog.NewLogger(boshlog.LevelNone)
			stdOut = gbytes.NewBuffer()
			stdErr = gbytes.NewBuffer()
			userInterface = boshui.NewWriterUI(stdOut, stdErr, logger)
			fs = fakesys.NewFakeFileSystem()
			fs.EnableStrictTempRootBehavior()
			deploymentManifestPath = filepath.Join("/", "path", "to", "manifest.yml")
			deploymentStatePath = filepath.Join("/", "path", "to", "manifest-state.json")
			fs.RegisterOpenFile(deploymentManifestPath, &fakesys.FakeFile{
				Stats: &fakesys.FakeFileStats{FileType: fakesys.FakeFileTypeFile},
			})

			err := fs.WriteFileString(deploymentManifestPath, "")
			Expect(err).ToNot(HaveOccurred())

			mockDeployer = &deploymentfakes.FakeDeployer{}
			mockInstaller = &installationfakes.FakeInstaller{}
			mockInstallerFactory = &installationfakes.FakeInstallerFactory{}

			releaseReader = &fakebirel.FakeReader{}
			releaseManager = biinstall.NewReleaseManager(logger)

			mockAgentClientFactory = &cmdfakes.FakeAgentClientFactory{}
			mockAgentClient = &agentclientfakes.FakeAgentClient{}
			mockAgentClientFactory.NewAgentClientReturns(mockAgentClient, nil)

			mockCloudFactory = &cloudfakes.FakeFactory{}

			mockBlobstoreFactory = &blobstorefakes.FakeFactory{}
			mockBlobstore = &blobstorefakes.FakeBlobstore{}
			mockBlobstoreFactory.CreateReturns(mockBlobstore, nil)

			mockVMManagerFactory = &vmfakes.FakeManagerFactory{}
			fakeVMManager = &vmfakes.FakeManager{}
			mockVMManagerFactory.NewManagerReturns(fakeVMManager)

			fakeStemcellExtractor = stemcellfakes.NewFakeExtractor()
			mockStemcellManager = &stemcellfakes.FakeManager{}
			fakeStemcellManagerFactory = stemcellfakes.NewFakeManagerFactory()

			fakeReleaseSetParser = &setmanifestfakes.FakeParser{}
			fakeInstallationParser = &manifestfakes.FakeParser{}
			fakeDeploymentParser = &fakebideplmanifest.FakeParser{}
			fakeDeploymentTemplateFactory = &fakebidepltpl.FakeDeploymentTemplateFactory{}

			mockLegacyDeploymentStateMigrator = &configfakes.FakeLegacyDeploymentStateMigrator{}

			configUUIDGenerator = &fakeuuid.FakeGenerator{}
			configUUIDGenerator.GeneratedUUID = directorID
			setupDeploymentStateService = biconfig.NewFileSystemDeploymentStateService(fs, configUUIDGenerator, logger, biconfig.DeploymentStatePath(deploymentManifestPath, ""))

			fakeDeploymentValidator = fakebideplmanifest.NewFakeValidator()

			fakeStage = fakeui.NewFakeStage()

			fakeUUIDGenerator = &fakeuuid.FakeGenerator{}

			manifestSHA = "ed173647f91a1001fa3859cb7857b0318794a7e92b40412146a93bebfb052218c91c0299e7b495470bf67b462722b807e8db7b9df3b59866451efcf4ae9e27a4"
			Expect(err).ToNot(HaveOccurred())

			cpiReleaseTarballPath = filepath.Join("/", "release", "tarball", "path")

			stemcellTarballPath = filepath.Join("/", "stemcell", "tarball", "path")

			// create input files
			err = fs.WriteFileString(cpiReleaseTarballPath, "")
			Expect(err).ToNot(HaveOccurred())
			err = fs.WriteFileString(stemcellTarballPath, "")
			Expect(err).ToNot(HaveOccurred())

			// deployment exists
			err = fs.WriteFileString(deploymentManifestPath, "")
			Expect(err).ToNot(HaveOccurred())

			// deployment is valid
			fakeDeploymentValidator.SetValidateBehavior([]fakebideplmanifest.ValidateOutput{
				{Err: nil},
			})
			fakeDeploymentValidator.SetValidateReleaseJobsBehavior([]fakebideplmanifest.ValidateReleaseJobsOutput{
				{Err: nil},
			})

			// stemcell exists
			err = fs.WriteFile(stemcellTarballPath, []byte{})
			Expect(err).ToNot(HaveOccurred())

			releaseSetManifest = birelsetmanifest.Manifest{
				Releases: []birelmanifest.ReleaseRef{
					{
						Name: "fake-cpi-release-name",
						URL:  "file://" + cpiReleaseTarballPath,
					},
				},
			}

			// parsed CPI deployment manifest
			installationManifest = biinstallmanifest.Manifest{
				Templates: []biinstallmanifest.ReleaseJobRef{
					{Name: "fake-cpi-release-job-name", Release: "fake-cpi-release-name"},
				},
				Mbus: mbusURL,
				Cert: biinstallmanifest.Certificate{
					CA: validCACert,
				},
			}

			// parsed BOSH deployment manifest
			boshDeploymentManifest = bideplmanifest.Manifest{
				Name: "fake-deployment-name",
				Jobs: []bideplmanifest.Job{
					{
						Name: "fake-job-name",
					},
				},
				ResourcePools: []bideplmanifest.ResourcePool{
					{
						Stemcell: bideplmanifest.StemcellRef{
							URL: "file://" + stemcellTarballPath,
						},
					},
				},
			}
			fakeDeploymentTemplateFactory.NewDeploymentTemplateFromPathReturns(template, nil)
			fakeDeploymentParser.ParseReturns(boshDeploymentManifest, nil)

			// parsed/extracted CPI release
			cpiRelease = &fakebirel.FakeRelease{}
			cpiRelease.NameReturns("fake-cpi-release-name")
			cpiRelease.VersionReturns("1.0")

			job := boshjob.NewJob(NewResource("fake-cpi-release-job-name", "job-fp", nil))
			job.Templates = map[string]string{"templates/cpi.erb": "bin/cpi"}
			cpiRelease.JobsReturns([]*boshjob.Job{job})
			cpiRelease.FindJobByNameStub = func(jobName string) (boshjob.Job, bool) {
				for _, job := range cpiRelease.Jobs() {
					if job.Name() == jobName {
						return *job, true
					}
				}
				return boshjob.Job{}, false
			}

			releaseReader.ReadStub = func(path string) (boshrel.Release, error) {
				Expect(path).To(Equal(cpiReleaseTarballPath))
				return cpiRelease, nil
			}

			defaultCreateEnvOpts = opts.CreateEnvOpts{
				Args: opts.CreateEnvArgs{
					Manifest: opts.FileBytesWithPathArg{Path: deploymentManifestPath},
				},
			}
			stemcellApiVersion = 2
			cpiApiVersion = 2
		})

		JustBeforeEach(func() {
			doGet := func(deploymentManifestPath string, statePath string, deploymentVars boshtpl.Variables, deploymentOp patch.Op) cmd.DeploymentPreparer {
				deploymentStateService := biconfig.NewFileSystemDeploymentStateService(fs, configUUIDGenerator, logger, biconfig.DeploymentStatePath(deploymentManifestPath, statePath))
				deploymentRepo := biconfig.NewDeploymentRepo(deploymentStateService)
				releaseRepo := biconfig.NewReleaseRepo(deploymentStateService, fakeUUIDGenerator)
				stemcellRepo := biconfig.NewStemcellRepo(deploymentStateService, fakeUUIDGenerator)
				deploymentRecord := deployment.NewRecord(deploymentRepo, releaseRepo, stemcellRepo)

				tarballCache := bitarball.NewCache("fake-base-path", fs, logger)
				tarballProvider := bitarball.NewProvider(tarballCache, fs, nil, 1, 0, logger)

				cpiInstaller := bicpirel.CpiInstaller{
					ReleaseManager:   releaseManager,
					InstallerFactory: mockInstallerFactory,
				}
				releaseFetcher := biinstall.NewReleaseFetcher(tarballProvider, releaseReader, releaseManager)
				stemcellFetcher := bistemcell.Fetcher{
					TarballProvider:   tarballProvider,
					StemcellExtractor: fakeStemcellExtractor,
				}
				releaseSetAndInstallationManifestParser := cmd.ReleaseSetAndInstallationManifestParser{
					ReleaseSetParser:   fakeReleaseSetParser,
					InstallationParser: fakeInstallationParser,
				}

				deploymentManifestParser := cmd.NewDeploymentManifestParser(
					fakeDeploymentParser,
					fakeDeploymentValidator,
					releaseManager,
					fakeDeploymentTemplateFactory,
				)

				fakeInstallationUUIDGenerator := &fakeuuid.FakeGenerator{}
				fakeInstallationUUIDGenerator.GeneratedUUID = "fake-installation-id"
				targetProvider := biinstall.NewTargetProvider(
					deploymentStateService,
					fakeInstallationUUIDGenerator,
					filepath.Join("fake-install-dir"),
					"",
				)
				tempRootConfigurator := cmd.NewTempRootConfigurator(fs)

				return cmd.NewDeploymentPreparer(
					userInterface,
					logger,
					"deployCmd",
					deploymentStateService,
					mockLegacyDeploymentStateMigrator,
					releaseManager,
					deploymentRecord,
					mockCloudFactory,
					fakeStemcellManagerFactory,
					mockAgentClientFactory,
					mockVMManagerFactory,
					mockBlobstoreFactory,
					mockDeployer,
					deploymentManifestPath,
					deploymentVars,
					deploymentOp,
					cpiInstaller,
					releaseFetcher,
					stemcellFetcher,
					releaseSetAndInstallationManifestParser,
					deploymentManifestParser,
					tempRootConfigurator,
					targetProvider,
				)
			}

			command = cmd.NewCreateEnvCmd(userInterface, doGet)

			mockLegacyDeploymentStateMigrator.MigrateIfExistsReturns(false, nil)

			extractedStemcell = bistemcell.NewExtractedStemcell(
				bistemcell.Manifest{
					Name:            "fake-stemcell-name",
					Version:         "fake-stemcell-version",
					SHA1:            "fake-stemcell-sha1",
					ApiVersion:      stemcellApiVersion,
					CloudProperties: biproperty.Map{},
				},
				"fake-extracted-path",
				nil,
				fs,
			)

			stemcellTarballPath = filepath.Join("/", "stemcell", "tarball", "path")

			cloudStemcell = stemcellfakes.NewFakeCloudStemcell(
				"fake-stemcell-cid", "fake-stemcell-name", "fake-stemcell-version", stemcellApiVersion)

			mockCloud = &cloudfakes.FakeCloud{}
			mockCloud.InfoReturns(bicloud.CpiInfo{ApiVersion: cpiApiVersion}, nil)
			mockCloud.StringReturns("")

			fakeStemcellExtractor.SetExtractBehavior(stemcellTarballPath, extractedStemcell, nil)

			fakeStemcellManagerFactory.SetNewManagerBehavior(mockCloud, mockStemcellManager)

			mockStemcellManager.UploadReturns(cloudStemcell, nil)

			mockStemcellManager.DeleteUnusedReturns(nil)

			fakeReleaseSetParser.ParseReturns(releaseSetManifest, nil)
			template := bidepltpl.NewDeploymentTemplate([]byte("--- {\"test\":true}"))
			fakeDeploymentTemplateFactory.NewDeploymentTemplateFromPathReturns(template, nil)
			fakeDeploymentParser.ParseReturns(boshDeploymentManifest, nil)
			fakeInstallationParser.ParseReturns(installationManifest, nil)

			installationPath := filepath.Join("fake-install-dir", "fake-installation-id")
			target := biinstall.NewTarget(installationPath, "")

			installedJob := biinstall.NewInstalledJob(
				biinstall.RenderedJobRef{
					Name: "fake-cpi-release-job-name",
				},
				filepath.Join(target.JobsPath(), "fake-cpi-release-job-name"),
			)

			mockInstallerFactory.NewInstallerReturns(mockInstaller)

			installation := biinstall.NewInstallation(target, []biinstall.InstalledJob{installedJob},
				installationManifest)

			mockInstaller.InstallStub = func(_ biinstallmanifest.Manifest, stage boshui.Stage) (biinstall.Installation, error) {
				Expect(fakeStage.SubStages).To(ContainElement(stage))
				return installation, nil
			}
			mockInstaller.CleanupReturns(nil)

			mockDeployer.DeployStub = func(_ bicloud.Cloud, _ bideplmanifest.Manifest, _ bistemcell.CloudStemcell, _ bivm.Manager, _ biblobstore.Blobstore, _ bool, _ []string, stage boshui.Stage, _ bool) (deployment.Deployment, error) {
				Expect(fakeStage.SubStages).To(ContainElement(stage))
				return nil, expectedDeployError
			}

			mockCloudFactory.NewCloudReturns(mockCloud, nil)
		})

		Describe("prints the deployment manifest and state file", func() {
			It("prints the deployment manifest", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())
				Expect(stdOut).To(gbytes.Say("Deployment manifest: '" + regexp.QuoteMeta(filepath.Join("/", "path", "to", "manifest.yml")) + "'"))
			})

			Context("when state file is NOT specified", func() {
				It("prints the default state file path", func() {
					err := command.Run(fakeStage, defaultCreateEnvOpts)
					Expect(err).NotTo(HaveOccurred())
					Expect(stdOut).To(gbytes.Say("Deployment state: '" + regexp.QuoteMeta(filepath.Join("/", "path", "to", "manifest-state.json")) + "'"))
				})
			})

			Context("when state file is specified", func() {
				It("prints specified state file path", func() {
					createEnvOptsWithStatePath := opts.CreateEnvOpts{
						StatePath: filepath.Join("/", "specified", "path", "to", "cool-state.json"),
						Args: opts.CreateEnvArgs{
							Manifest: opts.FileBytesWithPathArg{Path: deploymentManifestPath},
						},
					}

					err := command.Run(fakeStage, createEnvOptsWithStatePath)
					Expect(err).NotTo(HaveOccurred())
					Expect(stdOut).To(gbytes.Say("Deployment state: '" + regexp.QuoteMeta(filepath.Join("/", "specified", "path", "to", "cool-state.json")) + "'"))
				})
			})
		})

		It("does not migrate the legacy bosh-deployments.yml if manifest-state.json exists", func() {
			err := fs.WriteFileString(deploymentStatePath, "{}")
			Expect(err).ToNot(HaveOccurred())

			err = command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			pathArg, _, _, _ := fakeInstallationParser.ParseArgsForCall(0)
			Expect(pathArg).To(Equal(deploymentManifestPath))
			Expect(mockLegacyDeploymentStateMigrator.MigrateIfExistsCallCount()).To(Equal(0))
		})

		It("migrates the legacy bosh-deployments.yml if manifest-state.json does not exist", func() {
			err := fs.RemoveAll(deploymentStatePath)
			Expect(err).ToNot(HaveOccurred())

			mockLegacyDeploymentStateMigrator.MigrateIfExistsReturns(true, nil)

			err = command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			pathArg, _, _, _ := fakeInstallationParser.ParseArgsForCall(0)
			Expect(pathArg).To(Equal(deploymentManifestPath))
			Expect(mockLegacyDeploymentStateMigrator.MigrateIfExistsCallCount()).To(Equal(1))

			Expect(stdOut).To(gbytes.Say("Deployment manifest: '" + regexp.QuoteMeta(filepath.Join("/", "path", "to", "manifest.yml")) + "'"))
			Expect(stdOut).To(gbytes.Say("Deployment state: '" + regexp.QuoteMeta(filepath.Join("/", "path", "to", "manifest-state.json")) + "'"))
			Expect(stdOut).To(gbytes.Say("Migrated legacy deployments file: '" + regexp.QuoteMeta(filepath.Join("/", "path", "to", "bosh-deployments.yml")) + "'"))
		})

		It("sets the temp root", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			Expect(fs.TempRootPath).To(Equal(filepath.Join("fake-install-dir", "fake-installation-id", "tmp")))
		})

		Context("when setting the temp root fails", func() {
			It("returns an error", func() {
				fs.ChangeTempRootErr = errors.New("fake ChangeTempRootErr")
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(Equal("Setting temp root: fake ChangeTempRootErr"))
			})
		})

		It("parses the installation manifest", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			pathArg, _, _, _ := fakeInstallationParser.ParseArgsForCall(0)
			Expect(pathArg).To(Equal(deploymentManifestPath))
		})

		It("parses the deployment manifest", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			actualManifestPath := fakeDeploymentTemplateFactory.NewDeploymentTemplateFromPathArgsForCall(0)
			Expect(actualManifestPath).To(Equal(deploymentManifestPath))

			actualInterpolatedTemplate, actualPath := fakeDeploymentParser.ParseArgsForCall(0)
			Expect(actualInterpolatedTemplate.Content()).To(Equal([]byte("test: true\n")))
			Expect(actualPath).To(Equal(deploymentManifestPath))
		})

		It("validates bosh deployment manifest", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			Expect(fakeDeploymentValidator.ValidateInputs).To(Equal([]fakebideplmanifest.ValidateInput{
				{Manifest: boshDeploymentManifest, ReleaseSetManifest: releaseSetManifest},
			}))
		})

		It("validates jobs in manifest refer to job in releases", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			Expect(fakeDeploymentValidator.ValidateReleaseJobsInputs).To(Equal([]fakebideplmanifest.ValidateReleaseJobsInput{
				{Manifest: boshDeploymentManifest, ReleaseManager: releaseManager},
			}))
		})

		It("logs validating stages", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())

			Expect(fakeStage.PerformCalls[0]).To(Equal(&fakeui.PerformCall{
				Name: "validating",
				Stage: &fakeui.FakeStage{
					PerformCalls: []*fakeui.PerformCall{
						{Name: "Validating release 'fake-cpi-release-name'"},
						{Name: "Validating cpi release"},
						{Name: "Validating deployment manifest"},
						{Name: "Validating stemcell"},
					},
				},
			}))
		})

		It("installs the CPI locally", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			Expect(mockInstaller.InstallCallCount()).To(Equal(1))
			Expect(mockCloudFactory.NewCloudCallCount()).To(Equal(1))
		})

		Context("when the stemcell does or does not advertise the systemd-jobs feature", func() {
			stemcellWithFeatures := func(features []string) {
				extractedStemcell = bistemcell.NewExtractedStemcell(
					bistemcell.Manifest{
						Name:            "fake-stemcell-name",
						Version:         "fake-stemcell-version",
						SHA1:            "fake-stemcell-sha1",
						ApiVersion:      stemcellApiVersion,
						CloudProperties: biproperty.Map{},
						AgentFeatures:   features,
					},
					"fake-extracted-path",
					nil,
					fs,
				)
				fakeStemcellExtractor.SetExtractBehavior(stemcellTarballPath, extractedStemcell, nil)
			}

			It("tells the deployer that systemd jobs are supported when the feature is advertised", func() {
				stemcellWithFeatures([]string{"systemd-jobs"})

				Expect(command.Run(fakeStage, defaultCreateEnvOpts)).To(Succeed())

				Expect(mockDeployer.DeployCallCount()).To(Equal(1))
				_, _, _, _, _, _, _, _, systemdJobsSupported := mockDeployer.DeployArgsForCall(0)
				Expect(systemdJobsSupported).To(BeTrue())
			})

			It("tells the deployer that systemd jobs are not supported otherwise", func() {
				stemcellWithFeatures(nil)

				Expect(command.Run(fakeStage, defaultCreateEnvOpts)).To(Succeed())

				Expect(mockDeployer.DeployCallCount()).To(Equal(1))
				_, _, _, _, _, _, _, _, systemdJobsSupported := mockDeployer.DeployArgsForCall(0)
				Expect(systemdJobsSupported).To(BeFalse())
			})
		})

		Context("when stemcell advertises http agent password verifiers feature", func() {
			JustBeforeEach(func() {
				extractedStemcell = bistemcell.NewExtractedStemcell(
					bistemcell.Manifest{
						Name:            "fake-stemcell-name",
						Version:         "fake-stemcell-version",
						SHA1:            "fake-stemcell-sha1",
						ApiVersion:      stemcellApiVersion,
						CloudProperties: biproperty.Map{},
						AgentFeatures:   []string{agentpassword.Feature},
					},
					"fake-extracted-path",
					nil,
					fs,
				)
				fakeStemcellExtractor.SetExtractBehavior(stemcellTarballPath, extractedStemcell, nil)

				installationManifest.Properties = biproperty.Map{
					"agent": biproperty.Map{
						"mbus": "https://vcap:some-secret-pw@127.0.0.1:6868",
					},
				}
				installationManifest.Mbus = "https://vcap:director-client-pw@127.0.0.1:6868"
				fakeInstallationParser.ParseReturns(installationManifest, nil)

				boshDeploymentManifest.ResourcePools[0].Env = biproperty.Map{
					"bosh": biproperty.Map{
						"mbus": biproperty.Map{
							"urls": biproperty.List{"https://vcap:rp-secret-pw@127.0.0.1:6868"},
						},
					},
				}
				fakeDeploymentParser.ParseReturns(boshDeploymentManifest, nil)
			})

			It("hashes installationManifest agent.mbus before passing to CPI installer, while preserving client mbus", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())

				Expect(mockInstaller.InstallCallCount()).To(Equal(1))
				installedManifest, _ := mockInstaller.InstallArgsForCall(0)
				agentProps := installedManifest.Properties["agent"].(biproperty.Map)
				Expect(agentProps["mbus"]).To(HavePrefix("https://vcap:bosh-hmac-sha256$"))

				Expect(mockAgentClientFactory.NewAgentClientCallCount()).To(Equal(1))
				_, agentClientMbus, _ := mockAgentClientFactory.NewAgentClientArgsForCall(0)
				Expect(agentClientMbus).To(Equal("https://vcap:director-client-pw@127.0.0.1:6868"))

				Expect(mockBlobstoreFactory.CreateCallCount()).To(Equal(1))
				blobstoreMbus, _ := mockBlobstoreFactory.CreateArgsForCall(0)
				Expect(blobstoreMbus).To(Equal("https://vcap:director-client-pw@127.0.0.1:6868"))
			})

			It("hashes every HTTPS mbus URL in every resource pool while preserving client mbus", func() {
				originalURLs := map[string]biproperty.List{
					"unused-pool": {
						"https://vcap:unused-first-password@127.0.0.1:6868",
						"https://vcap:unused-second-password@127.0.0.2:6868",
					},
					"selected-pool": {
						"https://vcap:selected-first-password@127.0.0.3:6868",
						"https://vcap:selected-second-password@127.0.0.4:6868",
					},
				}
				poolTemplate := boshDeploymentManifest.ResourcePools[0]
				boshDeploymentManifest.ResourcePools = nil
				boshDeploymentManifest.Jobs[0].ResourcePool = "selected-pool"
				for _, name := range []string{"unused-pool", "selected-pool"} {
					pool := poolTemplate
					pool.Name = name
					pool.Env = biproperty.Map{
						"bosh": biproperty.Map{
							"mbus": biproperty.Map{
								"urls": append(biproperty.List{}, originalURLs[name]...),
							},
						},
					}
					boshDeploymentManifest.ResourcePools = append(boshDeploymentManifest.ResourcePools, pool)
				}
				fakeDeploymentParser.ParseReturns(boshDeploymentManifest, nil)

				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())

				Expect(mockDeployer.DeployCallCount()).To(Equal(1))
				_, deployedManifest, _, _, _, _, _, _, _ := mockDeployer.DeployArgsForCall(0)
				Expect(deployedManifest.ResourcePools).To(HaveLen(2))
				for _, pool := range deployedManifest.ResourcePools {
					mbus := pool.Env["bosh"].(biproperty.Map)["mbus"].(biproperty.Map)
					urls := mbus["urls"].(biproperty.List)
					Expect(urls).To(HaveLen(2))
					for i, raw := range urls {
						hashedURL, err := url.Parse(raw.(string))
						Expect(err).NotTo(HaveOccurred())
						hashedPassword, _ := hashedURL.User.Password()
						verifier, err := agentpassword.ParseHashedPassword(hashedPassword)
						Expect(err).NotTo(HaveOccurred())
						originalURL, err := url.Parse(originalURLs[pool.Name][i].(string))
						Expect(err).NotTo(HaveOccurred())
						originalPassword, _ := originalURL.User.Password()
						Expect(verifier.Matches(originalPassword)).To(BeTrue())
					}
				}

				Expect(mockAgentClientFactory.NewAgentClientCallCount()).To(Equal(1))
				_, agentClientMbus, _ := mockAgentClientFactory.NewAgentClientArgsForCall(0)
				Expect(agentClientMbus).To(Equal("https://vcap:director-client-pw@127.0.0.1:6868"))
			})

			Context("when cloud_provider.properties.agent.mbus is an https URL with no password", func() {
				JustBeforeEach(func() {
					installationManifest.Properties = biproperty.Map{
						"agent": biproperty.Map{
							"mbus": "https://vcap@127.0.0.1:6868",
						},
					}
					fakeInstallationParser.ParseReturns(installationManifest, nil)
				})

				It("returns an error containing 'URL missing password' and does not install or deploy", func() {
					err := command.Run(fakeStage, defaultCreateEnvOpts)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("URL missing password"))
					Expect(mockInstaller.InstallCallCount()).To(Equal(0))
					Expect(mockDeployer.DeployCallCount()).To(Equal(0))
				})
			})

			Context("when a resource pool env.bosh.mbus.urls entry is an https URL with no password", func() {
				JustBeforeEach(func() {
					boshDeploymentManifest.ResourcePools[0].Env = biproperty.Map{
						"bosh": biproperty.Map{
							"mbus": biproperty.Map{
								"urls": biproperty.List{"https://vcap@127.0.0.1:6868"},
							},
						},
					}
					fakeDeploymentParser.ParseReturns(boshDeploymentManifest, nil)
				})

				It("returns an error containing 'URL missing password' and does not install or deploy", func() {
					err := command.Run(fakeStage, defaultCreateEnvOpts)
					Expect(err).To(HaveOccurred())
					Expect(err.Error()).To(ContainSubstring("URL missing password"))
					Expect(mockInstaller.InstallCallCount()).To(Equal(0))
					Expect(mockDeployer.DeployCallCount()).To(Equal(0))
				})
			})
		})

		Context("when stemcell does not advertise http agent password verifiers feature", func() {
			JustBeforeEach(func() {
				installationManifest.Properties = biproperty.Map{
					"agent": biproperty.Map{
						"mbus": "https://vcap:some-secret-pw@127.0.0.1:6868",
					},
				}
				installationManifest.Mbus = "https://vcap:director-client-pw@127.0.0.1:6868"
				fakeInstallationParser.ParseReturns(installationManifest, nil)

				boshDeploymentManifest.ResourcePools[0].Env = biproperty.Map{
					"bosh": biproperty.Map{
						"mbus": biproperty.Map{
							"urls": biproperty.List{"https://vcap:rp-secret-pw@127.0.0.1:6868"},
						},
					},
				}
				fakeDeploymentParser.ParseReturns(boshDeploymentManifest, nil)
			})

			It("leaves installationManifest agent.mbus unchanged", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())

				Expect(mockInstaller.InstallCallCount()).To(Equal(1))
				installedManifest, _ := mockInstaller.InstallArgsForCall(0)
				agentProps := installedManifest.Properties["agent"].(biproperty.Map)
				Expect(agentProps["mbus"]).To(Equal("https://vcap:some-secret-pw@127.0.0.1:6868"))
			})

			It("passes resource pool URLs to the deployer unchanged", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())

				Expect(mockDeployer.DeployCallCount()).To(Equal(1))
				_, deployedManifest, _, _, _, _, _, _, _ := mockDeployer.DeployArgsForCall(0)
				Expect(deployedManifest.ResourcePools).To(HaveLen(1))
				boshMap := deployedManifest.ResourcePools[0].Env["bosh"].(biproperty.Map)
				mbusMap := boshMap["mbus"].(biproperty.Map)
				urls := mbusMap["urls"].(biproperty.List)
				Expect(urls).To(HaveLen(1))
				Expect(urls[0].(string)).To(Equal("https://vcap:rp-secret-pw@127.0.0.1:6868"))
			})
		})

		It("adds a new 'installing CPI' event logger stage", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())

			Expect(fakeStage.PerformCalls[1]).To(Equal(&fakeui.PerformCall{
				Name:  "installing CPI",
				Stage: &fakeui.FakeStage{}, // mock installer doesn't add sub-stages
			}))
		})

		It("deletes the extracted CPI release", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			Expect(cpiRelease.CleanUpCallCount()).To(Equal(1))
		})

		It("extracts the stemcell", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			Expect(fakeStemcellExtractor.ExtractInputs).To(Equal([]stemcellfakes.ExtractInput{
				{TarballPath: stemcellTarballPath},
			}))
		})

		It("uploads the stemcell", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).ToNot(HaveOccurred())
			Expect(mockStemcellManager.UploadCallCount()).To(Equal(1))
			_, _, gotFix := mockStemcellManager.UploadArgsForCall(0)
			Expect(gotFix).To(BeFalse())
		})

		It("adds a new 'deploying' event logger stage", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())

			Expect(fakeStage.PerformCalls[2]).To(Equal(&fakeui.PerformCall{
				Name:  "deploying",
				Stage: &fakeui.FakeStage{}, // mock deployer doesn't add sub-stages
			}))
		})

		It("deploys", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			Expect(mockDeployer.DeployCallCount()).To(Equal(1))
		})

		It("updates the deployment record", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())

			deploymentState, err := setupDeploymentStateService.Load()
			Expect(err).ToNot(HaveOccurred())

			Expect(deploymentState.CurrentManifestSHA).To(Equal(manifestSHA))
			Expect(deploymentState.Releases).To(Equal([]biconfig.ReleaseRecord{
				{
					ID:      "fake-uuid-0",
					Name:    cpiRelease.Name(),
					Version: cpiRelease.Version(),
				},
			}))
		})

		It("deletes unused stemcells", func() {
			err := command.Run(fakeStage, defaultCreateEnvOpts)
			Expect(err).NotTo(HaveOccurred())
			Expect(mockStemcellManager.DeleteUnusedCallCount()).To(Equal(1))
		})

		Context("when SkipDrain is specified", func() {
			BeforeEach(func() {
				expectedSkipDrain = true
			})

			It("passes it through", func() {
				defaultCreateEnvOpts.SkipDrain = true

				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())

				Expect(mockDeployer.DeployCallCount()).To(Equal(1))
				_, _, _, _, _, gotSkipDrain, _, _, _ := mockDeployer.DeployArgsForCall(0)
				Expect(gotSkipDrain).To(Equal(expectedSkipDrain))
			})
		})

		Context("when deployment has not changed", func() {
			JustBeforeEach(func() {
				previousDeploymentState := biconfig.DeploymentState{
					DirectorID:        directorID,
					CurrentReleaseIDs: []string{"my-release-id-1"},
					Releases: []biconfig.ReleaseRecord{{
						ID:      "my-release-id-1",
						Name:    cpiRelease.Name(),
						Version: cpiRelease.Version(),
					}},
					CurrentStemcellID: "my-stemcellRecordID",
					Stemcells: []biconfig.StemcellRecord{{
						ID:      "my-stemcellRecordID",
						Name:    cloudStemcell.Name(),
						Version: cloudStemcell.Version(),
					}},
					CurrentManifestSHA: manifestSHA,
				}

				err := setupDeploymentStateService.Save(previousDeploymentState)
				Expect(err).ToNot(HaveOccurred())
			})

			It("skips deploy", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())
				Expect(stdOut).To(gbytes.Say("No deployment, stemcell or release changes. Skipping deploy."))
				Expect(mockDeployer.DeployCallCount()).To(Equal(0))
			})

			It("deploys if `recreate` flag is specified", func() {
				defaultCreateEnvOpts.Recreate = true

				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())
				Expect(mockDeployer.DeployCallCount()).To(Equal(1))
			})

			It("deploys if `recreate-persistent-disks` flag is specified", func() {
				defaultCreateEnvOpts.RecreatePersistentDisks = true

				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())
				Expect(mockDeployer.DeployCallCount()).To(Equal(1))
			})

			It("deploys if `fix-stemcell` flag is specified, even with no manifest or release changes", func() {
				defaultCreateEnvOpts.FixStemcell = true

				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())
				Expect(mockDeployer.DeployCallCount()).To(Equal(1))
			})

			It("passes `fix-stemcell` through to the stemcell upload", func() {
				defaultCreateEnvOpts.FixStemcell = true

				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())

				Expect(mockStemcellManager.UploadCallCount()).To(Equal(1))
				_, _, gotFix := mockStemcellManager.UploadArgsForCall(0)
				Expect(gotFix).To(BeTrue())
			})
		})

		Context("when parsing the cpi deployment manifest fails", func() {
			JustBeforeEach(func() {
				manifest := bideplmanifest.Manifest{}
				err := bosherr.Error("fake-parse-error")
				fakeDeploymentParser.ParseReturns(manifest, err)
			})

			It("returns error", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("Parsing deployment manifest"))
				Expect(err.Error()).To(ContainSubstring("fake-parse-error"))
				parsePath := fakeDeploymentTemplateFactory.NewDeploymentTemplateFromPathArgsForCall(0)
				Expect(parsePath).To(Equal(deploymentManifestPath))
			})
		})

		Context("when the cpi release does not contain a 'cpi' job", func() {
			BeforeEach(func() {
				cpiRelease.JobsReturns([]*boshjob.Job{
					boshjob.NewJob(NewResource("not-cpi", "job-fp", nil)),
				})
			})

			It("returns error", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(Equal("Found 0 releases containing a template that renders to target 'bin/cpi'. Expected to find 1. Releases inspected: [fake-cpi-release-name]\nrelease 'fake-cpi-release-name' must contain specified job 'fake-cpi-release-job-name'"))
			})
		})

		Context("when multiple releases are given", func() {
			var (
				otherReleaseTarballPath string
				otherRelease            *fakebirel.FakeRelease
			)

			BeforeEach(func() {
				otherReleaseTarballPath = filepath.Join("/", "path", "to", "other-release.tgz")
				err := fs.WriteFileString(otherReleaseTarballPath, "")
				Expect(err).ToNot(HaveOccurred())

				otherRelease = &fakebirel.FakeRelease{}
				otherRelease.NameReturns("other-release")
				otherRelease.VersionReturns("1234")
				otherRelease.JobsReturns([]*boshjob.Job{
					boshjob.NewJob(NewResource("not-cpi", "job-fp", nil)),
				})

				releaseReader.ReadStub = func(path string) (boshrel.Release, error) {
					switch path {
					case cpiReleaseTarballPath:
						return cpiRelease, nil
					case otherReleaseTarballPath:
						return otherRelease, nil
					default:
						panic(fmt.Sprintf("Unexpected release reading for path '%s'", path))
					}
				}

				releaseSetManifest = birelsetmanifest.Manifest{
					Releases: []birelmanifest.ReleaseRef{
						{
							Name: "fake-cpi-release-name",
							URL:  "file://" + cpiReleaseTarballPath,
						},
						{
							Name: "other-release",
							URL:  "file://" + otherReleaseTarballPath,
						},
					},
				}
			})

			It("installs the CPI release locally", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())
				Expect(mockInstaller.InstallCallCount()).To(Equal(1))
				Expect(mockCloudFactory.NewCloudCallCount()).To(Equal(1))
			})

			It("updates the deployment record", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())

				deploymentState, err := setupDeploymentStateService.Load()
				Expect(err).ToNot(HaveOccurred())

				Expect(deploymentState.CurrentManifestSHA).To(Equal(manifestSHA))
				Expect(deploymentState.Releases).To(Equal([]biconfig.ReleaseRecord{
					{
						ID:      "fake-uuid-0",
						Name:    cpiRelease.Name(),
						Version: cpiRelease.Version(),
					},
					{
						ID:      "fake-uuid-1",
						Name:    otherRelease.Name(),
						Version: otherRelease.Version(),
					},
				}))
			})

			Context("when one of the releases in the deployment has changed", func() {
				JustBeforeEach(func() {
					olderReleaseVersion := "1233"
					Expect(otherRelease.Version()).ToNot(Equal(olderReleaseVersion))
					previousDeploymentState := biconfig.DeploymentState{
						DirectorID:        directorID,
						CurrentReleaseIDs: []string{"existing-release-id-1", "existing-release-id-2"},
						Releases: []biconfig.ReleaseRecord{
							{
								ID:      "existing-release-id-1",
								Name:    cpiRelease.Name(),
								Version: cpiRelease.Version(),
							},
							{
								ID:      "existing-release-id-2",
								Name:    otherRelease.Name(),
								Version: olderReleaseVersion,
							},
						},
						CurrentStemcellID: "my-stemcellRecordID",
						Stemcells: []biconfig.StemcellRecord{{
							ID:      "my-stemcellRecordID",
							Name:    cloudStemcell.Name(),
							Version: cloudStemcell.Version(),
						}},
						CurrentManifestSHA: manifestSHA,
					}

					err := setupDeploymentStateService.Save(previousDeploymentState)
					Expect(err).ToNot(HaveOccurred())
				})

				It("updates the deployment record, clearing out unused releases", func() {
					err := command.Run(fakeStage, defaultCreateEnvOpts)
					Expect(err).NotTo(HaveOccurred())

					deploymentState, err := setupDeploymentStateService.Load()
					Expect(err).ToNot(HaveOccurred())

					Expect(deploymentState.CurrentManifestSHA).To(Equal(manifestSHA))
					keys := make([]string, 0)
					ids := make([]string, 0)
					for _, releaseRecord := range deploymentState.Releases {
						keys = append(keys, fmt.Sprintf("%s-%s", releaseRecord.Name, releaseRecord.Version))
						ids = append(ids, releaseRecord.ID)
					}
					Expect(deploymentState.CurrentReleaseIDs).To(ConsistOf(ids))
					Expect(keys).To(ConsistOf([]string{
						fmt.Sprintf("%s-%s", cpiRelease.Name(), cpiRelease.Version()),
						fmt.Sprintf("%s-%s", otherRelease.Name(), otherRelease.Version()),
					}))
				})
			})

			Context("when the deployment has not changed", func() {
				JustBeforeEach(func() {
					previousDeploymentState := biconfig.DeploymentState{
						DirectorID:        directorID,
						CurrentReleaseIDs: []string{"my-release-id-1", "my-release-id-2"},
						Releases: []biconfig.ReleaseRecord{
							{
								ID:      "my-release-id-1",
								Name:    cpiRelease.Name(),
								Version: cpiRelease.Version(),
							},
							{
								ID:      "my-release-id-2",
								Name:    otherRelease.Name(),
								Version: otherRelease.Version(),
							},
						},
						CurrentStemcellID: "my-stemcellRecordID",
						Stemcells: []biconfig.StemcellRecord{{
							ID:      "my-stemcellRecordID",
							Name:    cloudStemcell.Name(),
							Version: cloudStemcell.Version(),
						}},
						CurrentManifestSHA: manifestSHA,
					}

					err := setupDeploymentStateService.Save(previousDeploymentState)
					Expect(err).ToNot(HaveOccurred())
				})

				It("skips deploy", func() {
					err := command.Run(fakeStage, defaultCreateEnvOpts)
					Expect(err).NotTo(HaveOccurred())
					Expect(stdOut).To(gbytes.Say("No deployment, stemcell or release changes. Skipping deploy."))
					Expect(mockDeployer.DeployCallCount()).To(Equal(0))
				})

				It("deploys if recreate flag is specified", func() {
					defaultCreateEnvOpts.Recreate = true

					err := command.Run(fakeStage, defaultCreateEnvOpts)
					Expect(err).NotTo(HaveOccurred())
					Expect(mockDeployer.DeployCallCount()).To(Equal(1))
				})
			})
		})

		Context("when release name does not match the name in release tarball", func() {
			BeforeEach(func() {
				releaseSetManifest.Releases = []birelmanifest.ReleaseRef{
					{
						Name: "fake-other-cpi-release-name",
						URL:  "file://" + cpiReleaseTarballPath,
					},
				}
			})

			It("returns an error", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("Release name 'fake-other-cpi-release-name' does not match the name in release tarball 'fake-cpi-release-name'"))
			})
		})

		Context("When the stemcell tarball does not exist", func() {
			JustBeforeEach(func() {
				fakeStemcellExtractor.SetExtractBehavior(stemcellTarballPath, extractedStemcell, errors.New("no-stemcell-there"))
			})

			It("returns error", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("no-stemcell-there"))

				performCall := fakeStage.PerformCalls[0].Stage.PerformCalls[3]
				Expect(performCall.Name).To(Equal("Validating stemcell"))
				Expect(performCall.Error.Error()).To(ContainSubstring("no-stemcell-there"))
			})
		})

		Context("when release file does not exist", func() {
			BeforeEach(func() {
				releaseReader.ReadStub = func(path string) (boshrel.Release, error) {
					Expect(path).To(Equal(cpiReleaseTarballPath))
					return nil, errors.New("not there")
				}
			})

			It("returns error", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("not there"))

				performCall := fakeStage.PerformCalls[0].Stage.PerformCalls[0]
				Expect(performCall.Name).To(Equal("Validating release 'fake-cpi-release-name'"))
				Expect(performCall.Error.Error()).To(ContainSubstring("not there"))
			})
		})

		Context("when the deployment state file does not exist", func() {
			BeforeEach(func() {
				err := fs.RemoveAll(deploymentStatePath)
				Expect(err).ToNot(HaveOccurred())
			})

			It("creates a deployment state", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).ToNot(HaveOccurred())

				deploymentState, err := setupDeploymentStateService.Load()
				Expect(err).ToNot(HaveOccurred())

				Expect(deploymentState.DirectorID).To(Equal(directorID))
			})
		})

		Context("when the deployment manifest is invalid", func() {
			BeforeEach(func() {
				fakeDeploymentValidator.SetValidateBehavior([]fakebideplmanifest.ValidateOutput{
					{Err: bosherr.Error("fake-deployment-validation-error")},
				})
			})

			It("returns err", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("fake-deployment-validation-error"))
			})

			It("logs the failed event log", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())

				performCall := fakeStage.PerformCalls[0].Stage.PerformCalls[2]
				Expect(performCall.Name).To(Equal("Validating deployment manifest"))
				Expect(performCall.Error.Error()).To(Equal("Validating deployment manifest: fake-deployment-validation-error"))
			})
		})

		Context("when validating jobs fails", func() {
			BeforeEach(func() {
				fakeDeploymentValidator.SetValidateReleaseJobsBehavior([]fakebideplmanifest.ValidateReleaseJobsOutput{
					{Err: bosherr.Error("fake-jobs-validation-error")},
				})
			})

			It("returns err", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("fake-jobs-validation-error"))
			})

			It("logs the failed event log", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())

				performCall := fakeStage.PerformCalls[0].Stage.PerformCalls[2]
				Expect(performCall.Name).To(Equal("Validating deployment manifest"))
				Expect(performCall.Error.Error()).To(Equal("Validating deployment jobs refer to jobs in release: fake-jobs-validation-error"))
			})
		})

		Context("when uploading stemcell fails", func() {
			JustBeforeEach(func() {
				mockStemcellManager.UploadReturns(nil, bosherr.Error("fake-upload-error"))
			})

			It("returns an error", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("fake-upload-error"))
			})
		})

		Context("when deploy fails", func() {
			BeforeEach(func() {
				expectedDeployError = errors.New("fake-deploy-error")

				previousDeploymentState := biconfig.DeploymentState{
					CurrentReleaseIDs: []string{"my-release-id-1"},
					Releases: []biconfig.ReleaseRecord{{
						ID:      "my-release-id-1",
						Name:    cpiRelease.Name(),
						Version: cpiRelease.Version(),
					}},
					CurrentManifestSHA: "fake-manifest-sha",
				}

				err := setupDeploymentStateService.Save(previousDeploymentState)
				Expect(err).ToNot(HaveOccurred())
			})

			It("clears the deployment record", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring("fake-deploy-error"))

				deploymentState, err := setupDeploymentStateService.Load()
				Expect(err).ToNot(HaveOccurred())

				Expect(deploymentState.CurrentManifestSHA).To(Equal(""))
				Expect(deploymentState.Releases).To(Equal([]biconfig.ReleaseRecord{}))
				Expect(deploymentState.CurrentReleaseIDs).To(Equal([]string{}))
			})
		})

		Context("when there is no stemcell version in the stemcell manifest", func() {
			BeforeEach(func() {
				extractedStemcell = bistemcell.NewExtractedStemcell(
					bistemcell.Manifest{
						Name:            "fake-stemcell-name",
						Version:         "fake-stemcell-version",
						SHA1:            "fake-stemcell-sha1",
						CloudProperties: biproperty.Map{},
					},
					"fake-extracted-path",
					nil,
					fs,
				)
			})

			It("still deploys", func() {
				err := command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).ToNot(HaveOccurred())
			})
		})

		Context("the deployment state file exists", func() {
			It("reads the disks out of the file and passes their CIDs to the deployer", func() {
				err := fs.WriteFileString(deploymentStatePath, `
				{
					"disks": [
								{
									"id": "bc5dd497-b882-4397-6e9f-22f862277217",
									"cid": "disk-cid-from-state",
									"size": 51200,
									"cloud_properties": {
										"datastores": [
										"sharedVmfs-0"
										],
										"type": "thin"
									}
								}
							]
				}`)
				Expect(err).ToNot(HaveOccurred())

				err = command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())

				_, _, _, _, _, _, diskCIDs, _, _ := mockDeployer.DeployArgsForCall(0)
				Expect(diskCIDs).To(ConsistOf("disk-cid-from-state"))
			})

			It("constructs and empty array of disks using make, due to odd behavior in golang where empty var []string marshals as null", func() {
				err := fs.WriteFileString(deploymentStatePath, `
				{
					"disks": null
				}`)
				Expect(err).ToNot(HaveOccurred())

				err = command.Run(fakeStage, defaultCreateEnvOpts)
				Expect(err).NotTo(HaveOccurred())

				_, _, _, _, _, _, diskCIDs, _, _ := mockDeployer.DeployArgsForCall(0)
				jsonMarshalOfDisks, err := json.Marshal(diskCIDs)
				Expect(err).ToNot(HaveOccurred())
				Expect(string(jsonMarshalOfDisks)).To(Equal("[]"))
			})
		})
	})
})
