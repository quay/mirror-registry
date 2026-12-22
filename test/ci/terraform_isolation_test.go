package ci

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestExtendedTerraformJobIsolation(t *testing.T) {
	data, err := os.ReadFile("../../.github/workflows/extended-tests.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Env   map[string]string `yaml:"env"`
			Steps []struct {
				Name             string            `yaml:"name"`
				Run              string            `yaml:"run"`
				If               string            `yaml:"if"`
				With             map[string]string `yaml:"with"`
				Env              map[string]string `yaml:"env"`
				WorkingDirectory string            `yaml:"working-directory"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}

	// The jobs share a Terraform template, but must not share resource names
	// or firewall tags. The job-level suffix also applies during cleanup.
	owners := make(map[string]string)
	for _, name := range []string{"test-nonstandard-port", "test-upgrade-preserves-config"} {
		t.Run(name, func(t *testing.T) {
			job, ok := workflow.Jobs[name]
			if !ok {
				t.Fatalf("job %q not found", name)
			}
			var context, cleanupContext string
			for _, step := range job.Steps {
				if _, overrides := step.Env["TF_VAR_RESOURCE_SUFFIX"]; overrides {
					t.Fatal("resource suffix must be shared by provisioning and cleanup, not overridden per step")
				}
				switch step.Name {
				case "Initialize VM":
					context = step.With["terraform-context"]
				case "Terraform Destroy":
					cleanupContext = step.WorkingDirectory
					if step.If != "always()" || !strings.Contains(step.Run, "terraform destroy") {
						t.Fatal("Terraform cleanup must run even when the test fails")
					}
				}
			}
			if context == "" || cleanupContext != context {
				t.Fatalf("provisioning context %q and cleanup context %q must match", context, cleanupContext)
			}

			data, err := os.ReadFile(filepath.Join("../..", context, "main.tf"))
			if err != nil {
				t.Fatal(err)
			}
			template := string(data)
			variable := regexp.MustCompile(`(?s)variable "RESOURCE_SUFFIX"\s*\{([^}]+)\}`).FindStringSubmatch(template)
			if variable == nil {
				t.Fatal("shared Terraform context must declare RESOURCE_SUFFIX")
			}
			defaultValue := regexp.MustCompile(`default\s*=\s*"([^"]+)"`).FindStringSubmatch(variable[1])
			if defaultValue == nil || defaultValue[1] != "extended-port" {
				t.Fatal("Terraform must preserve the existing non-standard-port resource names by default")
			}
			suffix := job.Env["TF_VAR_RESOURCE_SUFFIX"]
			if suffix == "" {
				suffix = defaultValue[1]
			}

			// These are the three resource names and their two firewall tag lists.
			attributes := regexp.MustCompile(`(?m)^\s*(name|tags|target_tags)\s*=\s*(?:"([^"]+)"|\["([^"]+)"\])`).FindAllStringSubmatch(template, -1)
			if len(attributes) != 5 {
				t.Fatalf("expected three resource names and two tag lists; found %d attributes", len(attributes))
			}
			var instanceTag, firewallTag string
			for _, attribute := range attributes {
				value := attribute[2]
				if value == "" {
					value = attribute[3]
				}
				value = strings.ReplaceAll(value, "${var.RESOURCE_SUFFIX}", suffix)
				if !strings.Contains(value, suffix) {
					t.Errorf("%s %q does not use job suffix %q", attribute[1], value, suffix)
				}
				if owner, exists := owners[value]; exists && owner != name {
					t.Errorf("%s %q collides with job %s", attribute[1], value, owner)
				}
				owners[value] = name
				switch attribute[1] {
				case "tags":
					instanceTag = value
				case "target_tags":
					firewallTag = value
				}
			}
			if instanceTag == "" || firewallTag != instanceTag {
				t.Fatalf("instance tag %q and firewall target tag %q must match", instanceTag, firewallTag)
			}
		})
	}
}
