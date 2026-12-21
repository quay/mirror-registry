package ci

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestMirrorPullSecretIsNotLogged(t *testing.T) {
	for _, tool := range []string{"bash", "jq", "base64"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("requires %s", tool)
		}
	}

	data, err := os.ReadFile("../../.github/actions/mirror/action.yml")
	if err != nil {
		t.Fatal(err)
	}
	var action struct {
		Runs struct {
			Steps []struct {
				Name string            `yaml:"name"`
				Run  string            `yaml:"run"`
				Env  map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"runs"`
	}
	if err := yaml.Unmarshal(data, &action); err != nil {
		t.Fatal(err)
	}
	var script, mergedSecretPath string
	for _, step := range action.Runs.Steps {
		switch step.Name {
		case "Create pull secret":
			script = step.Run
		case "Mirror OCP Images":
			mergedSecretPath = step.Env["LOCAL_SECRET_JSON"]
		}
	}
	if script == "" || mergedSecretPath == "" {
		t.Fatal("expected pull-secret creation and mirroring steps")
	}

	const username = "unit-test-registry-user"
	const password = "unit-test-only-password"
	const sourceRegistry = "source.registry.invalid"
	const targetRegistry = "target.registry.invalid:8443"
	originalAuth := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
	pullSecret := `{"auths":{"` + sourceRegistry + `":{"auth":"` + originalAuth + `"}}}`

	// Run the real action script, but only with synthetic credentials and
	// isolated paths: never read or overwrite the runner's actual secret files.
	tempDir := t.TempDir()
	for _, filename := range []string{"pull-secret.json", "mirror-secret.json", "merged-secret.json"} {
		path := filepath.Join(tempDir, filename)
		quotedPath := "'" + strings.ReplaceAll(path, "'", "'\\''") + "'"
		script = strings.ReplaceAll(script, "/tmp/"+filename, quotedPath)
	}
	script = strings.ReplaceAll(script, "${{ inputs.quay-hostname }}", targetRegistry)
	mergedSecretPath = filepath.Join(tempDir, filepath.Base(mergedSecretPath))
	cmd := exec.Command("bash", "--noprofile", "--norc", "-e", "-o", "pipefail", "-c", script)
	cmd.Env = append(os.Environ(), "PULL_SECRET="+pullSecret)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pull-secret creation failed: %v", err)
	}
	for _, value := range []string{originalAuth, username, password} {
		if strings.Contains(string(output), value) {
			t.Error("pull-secret creation must not write credential material to stdout or stderr")
			break
		}
	}

	data, err = os.ReadFile(mergedSecretPath)
	if err != nil {
		t.Fatal(err)
	}
	var merged struct {
		Auths map[string]struct {
			Auth string `json:"auth"`
		} `json:"auths"`
	}
	if err := json.Unmarshal(data, &merged); err != nil {
		t.Fatal("merged pull secret must be valid JSON")
	}
	if len(merged.Auths) != 2 || merged.Auths[sourceRegistry].Auth != originalAuth {
		t.Error("merged pull secret must preserve the source registry credential")
	}
	if merged.Auths[targetRegistry].Auth != base64.StdEncoding.EncodeToString([]byte("init:password")) {
		t.Error("merged pull secret must include the test registry credential")
	}
}
