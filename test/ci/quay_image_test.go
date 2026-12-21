package ci

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	prSHA     = "f59021108187fc6231939f6138c2fef380f74695"
	baseImage = "registry.redhat.io/quay/quay-rhel8:v3.12.25"
	prImage   = "registry.redhat.io/quay/quay-rhel8:v3.12.26"
	resolver  = ".github/scripts/resolve-pr-quay-image.sh"
	baseEnv   = "QUAY_IMAGE=" + baseImage + "\n" +
		"REDIS_IMAGE=registry.redhat.io/rhel8/redis-6:1-1766406130\n" +
		"EE_IMAGE=quay.io/quay/mirror-registry-ee:latest\n" +
		"EE_BASE_IMAGE=registry.redhat.io/ansible-automation-platform-25/ee-minimal-rhel8:2.0\n" +
		"EE_BUILDER_IMAGE=registry.redhat.io/ansible-automation-platform-25/ansible-builder-rhel8:3.1.1\n" +
		"PAUSE_IMAGE=registry.access.redhat.com/ubi8/pause:8.10-5\n" +
		"SQLITE_IMAGE=quay.io/projectquay/sqlite-cli:latest\n"
)

type fixture struct {
	dir string
	env map[string]string
}

func newFixture(t *testing.T, prEnv string) *fixture {
	t.Helper()
	f := &fixture{dir: t.TempDir()}
	for _, dir := range []string{"bin", ".github/scripts"} {
		if err := os.MkdirAll(filepath.Join(f.dir, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	f.write(t, resolver, readFile(t, filepath.Join("../..", resolver)), 0644)
	f.write(t, ".env", baseEnv, 0644)
	f.write(t, "pr.env", prEnv, 0644)
	f.write(t, "bin/gh", `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$@" > "$GH_CALLS"
if [[ "${GH_EXIT_CODE:-0}" != 0 ]]; then exit "$GH_EXIT_CODE"; fi
cat "$GH_FIXTURE"
`, 0755)
	f.write(t, "bin/docker", `#!/usr/bin/env bash
set -euo pipefail
printf '%s\t' "$@" >> "$DOCKER_CALLS"
printf '\n' >> "$DOCKER_CALLS"
`, 0755)
	f.env = map[string]string{
		"PATH":              filepath.Join(f.dir, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"),
		"GITHUB_REPOSITORY": "quay/mirror-registry",
		"PR_HEAD_SHA":       prSHA,
		"PR_QUAY_IMAGE":     "",
		"QUAY_IMAGE":        "",
		"GH_EXIT_CODE":      "0",
		"GH_FIXTURE":        filepath.Join(f.dir, "pr.env"),
		"GH_CALLS":          filepath.Join(f.dir, "gh.calls"),
		"DOCKER_CALLS":      filepath.Join(f.dir, "docker.calls"),
		"GITHUB_ENV":        filepath.Join(f.dir, "github.env"),
		"GITHUB_OUTPUT":     filepath.Join(f.dir, "github.output"),
		"PWNED_FILE":        filepath.Join(f.dir, "executed-pr-code"),
	}
	return f
}

func (f *fixture) write(t *testing.T, name, contents string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(contents), mode); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (f *fixture) run(body string) (string, error) {
	cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", body)
	cmd.Dir = f.dir
	cmd.Env = os.Environ()
	for key, value := range f.env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return string(out), fmt.Errorf("%w: %s", err, stderr.String())
	}
	return string(out), nil
}

func TestResolvePRQuayImage(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		want    string
		wantErr string
	}{
		{name: "release tag", data: "QUAY_IMAGE=" + prImage + "\n", want: prImage},
		{name: "build tag", data: "QUAY_IMAGE=" + prImage + "-1\n", want: prImage + "-1"},
		{name: "CRLF", data: "# Images\r\nQUAY_IMAGE=" + prImage + "\r\n", want: prImage},
		{name: "PR data is not executed", data: "touch \"$PWNED_FILE\"\nQUAY_IMAGE=" + prImage + "\nOTHER=$(touch \"$PWNED_FILE\")\n", want: prImage},
		{name: "missing key", data: "REDIS_IMAGE=redis:1\n", wantErr: "exactly one"},
		{name: "duplicate key", data: "QUAY_IMAGE=" + prImage + "\nQUAY_IMAGE=" + prImage + "\n", wantErr: "exactly one"},
		{name: "duplicate empty key", data: "QUAY_IMAGE=" + prImage + "\nQUAY_IMAGE=\n", wantErr: "exactly one"},
		{name: "empty value", data: "QUAY_IMAGE=\n", wantErr: "QUAY_IMAGE must use"},
		{name: "untrusted registry", data: "QUAY_IMAGE=example.com/quay/quay-rhel8:v3.12.26\n", wantErr: "QUAY_IMAGE must use"},
		{name: "different repository", data: "QUAY_IMAGE=registry.redhat.io/other/quay-rhel8:v3.12.26\n", wantErr: "QUAY_IMAGE must use"},
		{name: "floating tag", data: "QUAY_IMAGE=registry.redhat.io/quay/quay-rhel8:latest\n", wantErr: "QUAY_IMAGE must use"},
		{name: "shell substitution", data: "QUAY_IMAGE=$(touch \"$PWNED_FILE\")\n", wantErr: "QUAY_IMAGE must use"},
		{name: "shell suffix", data: "QUAY_IMAGE=" + prImage + "; touch \"$PWNED_FILE\"\n", wantErr: "QUAY_IMAGE must use"},
		{name: "docker option", data: "QUAY_IMAGE=" + prImage + " --all-tags\n", wantErr: "QUAY_IMAGE must use"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, tt.data)
			out, err := f.run("bash " + resolver)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got output %q, error %v; want error containing %q", out, err, tt.wantErr)
				}
				if out != "" {
					t.Fatalf("invalid PR data produced output %q", out)
				}
			} else if err != nil || out != tt.want+"\n" {
				t.Fatalf("got output %q, error %v; want %q", out, err, tt.want+"\n")
			}
			wantCall := "api\n--header\nAccept: application/vnd.github.raw+json\nrepos/quay/mirror-registry/contents/.env?ref=" + prSHA + "\n"
			if got := readFile(t, f.env["GH_CALLS"]); got != wantCall {
				t.Fatalf("GitHub API arguments = %q; want %q", got, wantCall)
			}
			if _, err := os.Stat(f.env["PWNED_FILE"]); !os.IsNotExist(err) {
				t.Fatalf("PR contents executed, or marker could not be checked: %v", err)
			}
		})
	}
}

func TestRejectInvalidPRCommit(t *testing.T) {
	for _, sha := range []string{"", "main", prSHA[:39], prSHA + "0", strings.Repeat("g", 40)} {
		t.Run("sha="+sha, func(t *testing.T) {
			f := newFixture(t, "QUAY_IMAGE="+prImage+"\n")
			f.env["PR_HEAD_SHA"] = sha
			if out, err := f.run("bash " + resolver); err == nil || out != "" {
				t.Fatalf("invalid SHA accepted: output %q, error %v", out, err)
			}
			if _, err := os.Stat(f.env["GH_CALLS"]); !os.IsNotExist(err) {
				t.Fatalf("invalid SHA reached GitHub API: %v", err)
			}
		})
	}
}

func TestPRFetchFailureDoesNotFallBack(t *testing.T) {
	f := newFixture(t, "QUAY_IMAGE="+prImage+"\n")
	f.env["GH_EXIT_CODE"] = "1"
	if out, err := f.run("bash " + resolver); err == nil || out != "" {
		t.Fatalf("API failure did not fail closed: output %q, error %v", out, err)
	}
}

type step struct {
	Name string            `yaml:"name"`
	If   string            `yaml:"if"`
	Run  string            `yaml:"run"`
	Env  map[string]string `yaml:"env"`
	With map[string]string `yaml:"with"`
}

type job struct {
	Steps   []step            `yaml:"steps"`
	Outputs map[string]string `yaml:"outputs"`
}

func findStep(t *testing.T, steps []step, name string) step {
	t.Helper()
	for _, s := range steps {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("step %q not found", name)
	return step{}
}

func (f *fixture) loadGitHubEnv(t *testing.T) {
	t.Helper()
	for _, line := range strings.Split(readFile(t, f.env["GITHUB_ENV"]), "\n") {
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("invalid GITHUB_ENV entry %q", line)
		}
		f.env[key] = value
	}
}

// Execute the actual workflow shell steps with mocked GitHub and Docker commands.
// This catches regressions where pulling, saving, and build outputs select different images.
func TestWorkflowQuayImagePropagation(t *testing.T) {
	for _, name := range []string{"jobs.yml", "extended-tests.yml"} {
		t.Run(name, func(t *testing.T) {
			var workflow struct {
				Jobs map[string]job `yaml:"jobs"`
			}
			data := readFile(t, filepath.Join("../../.github/workflows", name))
			if err := yaml.Unmarshal([]byte(data), &workflow); err != nil {
				t.Fatal(err)
			}
			pullImages := workflow.Jobs["pull-images"]
			checkout := findStep(t, pullImages.Steps, "Checkout base branch")
			if checkout.With["ref"] != "" || checkout.With["persist-credentials"] != "false" {
				t.Fatal("credentialed resolver must retain the trusted base checkout without persisted credentials")
			}
			resolve := findStep(t, pullImages.Steps, "Resolve PR Quay image")
			if resolve.If != "github.event_name == 'pull_request_target'" ||
				resolve.Env["PR_HEAD_SHA"] != "${{ github.event.pull_request.head.sha }}" {
				t.Fatal("resolver must use the exact PR head SHA, only for PR events")
			}
			if pullImages.Outputs["quay-image"] != "${{ steps.images.outputs.quay }}" ||
				!strings.Contains(data, `--build-arg "QUAY_IMAGE=${{ needs.pull-images.outputs.quay-image }}"`) {
				t.Fatal("installer build must consume the resolved Quay image output")
			}
			pull := findStep(t, pullImages.Steps, "Resolve and pull images")
			save := findStep(t, pullImages.Steps, "Save images to tar")
			for _, event := range []string{"PR", "release"} {
				if event == "release" && name != "jobs.yml" {
					continue
				}
				t.Run(event, func(t *testing.T) {
					// A PR cannot override other image repositories in the privileged job.
					f := newFixture(t, "QUAY_IMAGE="+prImage+"\nREDIS_IMAGE=untrusted.example/redis:1\n")
					want := baseImage
					if event == "PR" {
						if out, err := f.run(resolve.Run); err != nil {
							t.Fatalf("resolve: %v\n%s", err, out)
						}
						f.loadGitHubEnv(t)
						want = prImage
					}
					if out, err := f.run(pull.Run); err != nil {
						t.Fatalf("pull: %v\n%s", err, out)
					}
					f.loadGitHubEnv(t)
					if out, err := f.run(save.Run); err != nil {
						t.Fatalf("save: %v\n%s", err, out)
					}
					calls := readFile(t, f.env["DOCKER_CALLS"])
					for _, command := range []string{"pull", "save"} {
						if !strings.Contains(calls, command+"\t"+want+"\t") {
							t.Errorf("docker %s did not use %s:\n%s", command, want, calls)
						}
					}
					if strings.Contains(calls, "untrusted.example") || (event == "PR" && strings.Contains(calls, baseImage)) {
						t.Fatalf("Docker used an unexpected image:\n%s", calls)
					}
					if out := readFile(t, f.env["GITHUB_OUTPUT"]); !strings.Contains(out, "quay="+want+"\n") {
						t.Fatalf("incorrect Quay build output:\n%s", out)
					}
					if got := readFile(t, filepath.Join(f.dir, ".env")); got != baseEnv {
						t.Fatal("resolver changed the trusted .env")
					}
					if event == "release" {
						if _, err := os.Stat(f.env["GH_CALLS"]); !os.IsNotExist(err) {
							t.Fatalf("release must not fetch PR data: %v", err)
						}
					}
				})
			}
		})
	}
}
