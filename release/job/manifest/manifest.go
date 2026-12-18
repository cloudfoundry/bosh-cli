package manifest

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	bosherr "github.com/cloudfoundry/bosh-utils/errors"
	boshsys "github.com/cloudfoundry/bosh-utils/system"
	"gopkg.in/yaml.v2"
	yamlv3 "gopkg.in/yaml.v3"
)

type Manifest struct {
	Name             string                        `yaml:"name"`
	Templates        map[string]string             `yaml:"templates"`
	Packages         []string                      `yaml:"packages"`
	Properties       map[string]PropertyDefinition `yaml:"properties"`
	SchemaVersion    string                        `yaml:"-"`
	HasSchemaVersion bool                          `yaml:"-"`
	Supervisor       string                        `yaml:"supervisor"`
	StartsAfter      []string                      `yaml:"starts_after"`
}

type PropertyDefinition struct {
	Description string      `yaml:"description"`
	Default     interface{} `yaml:"default"`
}

func NewManifestFromPath(path string, fs boshsys.FileSystem) (Manifest, error) {
	var manifest Manifest

	bytes, err := fs.ReadFile(path)
	if err != nil {
		return manifest, bosherr.WrapErrorf(err, "Reading job spec '%s'", path)
	}

	err = yaml.Unmarshal(bytes, &manifest)
	if err != nil {
		return manifest, bosherr.WrapErrorf(err, "Unmarshalling job spec '%s'", path)
	}

	manifest.SchemaVersion, manifest.HasSchemaVersion, err = schemaVersion(bytes)
	if err != nil {
		return manifest, bosherr.WrapErrorf(err, "Reading schema_version in job spec '%s'", path)
	}
	if manifest.Supervisor == "" {
		manifest.Supervisor = "monit"
		atLeast, err := versionAtLeast(manifest.SchemaVersion, "2.0")
		if err != nil {
			return manifest, bosherr.WrapErrorf(err, "Reading schema_version in job spec '%s'", path)
		}
		if atLeast {
			manifest.Supervisor = "bpm"
		}
	}
	if manifest.Supervisor != "monit" && manifest.Supervisor != "bpm" && manifest.Supervisor != "none" {
		return manifest, bosherr.Errorf("Invalid supervisor '%s' (must be monit, bpm, or none)", manifest.Supervisor)
	}

	return manifest, nil
}

func schemaVersion(contents []byte) (string, bool, error) {
	var document yamlv3.Node
	if err := yamlv3.Unmarshal(contents, &document); err != nil {
		return "", false, err
	}
	if len(document.Content) == 0 || document.Content[0].Kind != yamlv3.MappingNode {
		return "1.0", false, nil
	}
	root := document.Content[0]
	var version *yamlv3.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "schema_version" {
			version = root.Content[i+1]
			break
		}
	}
	if version == nil {
		return "1.0", false, nil
	}
	if version.Kind != yamlv3.ScalarNode || version.Style&yamlv3.TaggedStyle != 0 || version.Tag == "!!null" {
		return "", true, fmt.Errorf("schema_version must be a quoted \"MAJOR.MINOR\" string, e.g. \"2.10\" (add quotes)")
	}
	quoted := version.Style&(yamlv3.DoubleQuotedStyle|yamlv3.SingleQuotedStyle) != 0
	var normalized string
	if quoted {
		if !regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`).MatchString(version.Value) {
			return "", true, fmt.Errorf("schema_version must be a quoted \"MAJOR.MINOR\" string, e.g. \"2.10\"")
		}
		normalized = version.Value
	} else if regexp.MustCompile(`^[1-9][0-9]*$`).MatchString(version.Value) {
		normalized = version.Value + ".0"
	} else {
		return "", true, fmt.Errorf("schema_version must be a quoted \"MAJOR.MINOR\" string, e.g. \"2.10\" (add quotes)")
	}
	atLeast, err := versionAtLeast(normalized, "2.1")
	if err != nil {
		return "", true, fmt.Errorf("invalid schema_version '%s': %w", normalized, err)
	}
	if atLeast {
		return "", true, fmt.Errorf("unsupported schema_version '%s'; maximum supported version is 2.0", normalized)
	}
	return normalized, true, nil
}

func versionAtLeast(version, minimum string) (bool, error) {
	major, minor, err := parseMajorMinor(version)
	if err != nil {
		return false, err
	}
	minimumMajor, minimumMinor, err := parseMajorMinor(minimum)
	if err != nil {
		return false, err
	}
	return major > minimumMajor || major == minimumMajor && minor >= minimumMinor, nil
}

func parseMajorMinor(version string) (int, int, error) {
	majorPart, minorPart, found := strings.Cut(version, ".")
	if !found {
		return 0, 0, fmt.Errorf("version '%s' is not MAJOR.MINOR", version)
	}
	major, err := strconv.Atoi(majorPart)
	if err != nil {
		return 0, 0, err
	}
	minor, err := strconv.Atoi(minorPart)
	if err != nil {
		return 0, 0, err
	}
	return major, minor, nil
}
