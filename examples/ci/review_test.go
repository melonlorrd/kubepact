package ci_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func write(t *testing.T, dir, path string, content []byte) {
	t.Helper()
	name := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, content, 0700); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, b)
	}
	return strings.TrimSpace(string(b))
}

func commit(t *testing.T, dir, message string) string {
	t.Helper()
	git(t, dir, "add", ".")
	git(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", message)
	return git(t, dir, "rev-parse", "HEAD")
}

func reviewSteps(t *testing.T) map[string]string {
	t.Helper()
	var github struct {
		Jobs map[string]struct{ Steps []struct{ Run string } }
	}
	var gitlab map[string]struct{ Script []string }
	if err := yaml.Unmarshal(read(t, "github-actions.yml"), &github); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(read(t, "gitlab-ci.yml"), &gitlab); err != nil {
		t.Fatal(err)
	}
	steps := github.Jobs["review"].Steps
	return map[string]string{
		"github": steps[len(steps)-1].Run,
		"gitlab": strings.Join(gitlab["kubepact-review"].Script, "\n"),
	}
}

func imageDirectory(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	const release = "../../testdata/nonroot/releases/0.24.1"
	for _, path := range []string{"indexes", "blobs"} {
		if err := os.CopyFS(filepath.Join(dir, path), os.DirFS(release+"/"+path)); err != nil {
			t.Fatal(err)
		}
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(read(t, release+"/release.json"), &data); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(map[string]json.RawMessage{
		"apiVersion": data["apiVersion"], "images": data["images"], "blobs": data["blobs"],
	})
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, "images.json", b)
	return dir
}

func TestAdvisoryReview(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	for _, path := range []string{"cmd/kubepact", "internal"} {
		if err := os.CopyFS(filepath.Join(dir, path), os.DirFS("../../"+path)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"go.mod", "go.sum", "testdata/storage/profiles/arm64.json", "testdata/upgrade/old.yaml"} {
		write(t, dir, path, read(t, "../../"+path))
	}
	write(t, dir, "examples/ci/review.sh", read(t, "review.sh"))
	base := commit(t, dir, "Baseline")
	for _, path := range []string{"go.mod", "testdata/storage/profiles/arm64.json", "testdata/upgrade/old.yaml", "examples/ci/review.sh"} {
		write(t, dir, path, []byte("invalid candidate override"))
	}
	write(t, dir, "testdata/upgrade/new.yaml", read(t, "../../testdata/upgrade/new.yaml"))
	write(t, dir, "unchanged.yaml", read(t, "../../testdata/upgrade/old.yaml"))
	changed := strings.ReplaceAll(string(read(t, "../../testdata/upgrade/old.yaml")), "app: gateway", "app: replacement")
	write(t, dir, "selector.yaml", []byte(changed))
	write(t, dir, "invalid.yaml", []byte("bad: [PRIVATE_VALUE"))
	if err := os.Symlink("selector.yaml", filepath.Join(dir, "link.yaml")); err != nil {
		t.Fatal(err)
	}
	head := commit(t, dir, "Proposed upgrade")
	binary := filepath.Join(t.TempDir(), "kubepact")
	build := exec.Command("go", "build", "-o", binary, "../../cmd/kubepact")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %s", out)
	}
	images := imageDirectory(t)
	for provider, step := range reviewSteps(t) {
		for _, test := range []struct {
			file, reason string
			code         int
		}{
			{"unchanged.yaml", "No failed checks", 0},
			{"testdata/upgrade/new.yaml", "SERVICE_TRANSITION_GAP", 0},
			{"selector.yaml", "SELECTOR_IMMUTABLE", 0},
			{"invalid.yaml", "Checker exited 3", 3},
			{"link.yaml", "regular file", 3},
			{"missing.yaml", "regular file", 3},
		} {
			t.Run(provider+"/"+test.file, func(t *testing.T) {
				temp := t.TempDir()
				summary := filepath.Join(temp, "summary")
				cmd := exec.Command("sh", "-ec", step)
				cmd.Dir = dir
				cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + temp, "TMPDIR=" + temp,
					"GOPROXY=off", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
					"BASE_SHA=" + base, "GITHUB_SHA=" + head, "GITHUB_STEP_SUMMARY=" + summary,
					"CI_MERGE_REQUEST_DIFF_BASE_SHA=" + base, "CI_COMMIT_SHA=" + head,
					"BASELINE=testdata/upgrade/old.yaml", "CANDIDATE=" + test.file,
					"PROFILE=testdata/storage/profiles/arm64.json", "NAMESPACE=apps"}
				if test.file == "testdata/upgrade/new.yaml" {
					for _, key := range []string{"GOMODCACHE", "GOCACHE"} {
						value, err := exec.Command("go", "env", key).Output()
						if err != nil {
							t.Fatal(err)
						}
						cmd.Env = append(cmd.Env, key+"="+strings.TrimSpace(string(value)))
					}
				} else {
					cmd.Env = append(cmd.Env, "KUBEPACT_BIN="+binary)
				}
				if test.file == "unchanged.yaml" {
					cmd.Env = append(cmd.Env, "KUBEPACT_IMAGES="+images)
				}
				var stdout, stderr bytes.Buffer
				cmd.Stdout = &stdout
				cmd.Stderr = &stderr
				if err := cmd.Run(); cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != test.code {
					t.Fatalf("unexpected exit: %v %s", err, stderr.String())
				}
				output := stdout.String()
				if provider == "github" {
					if output != "" {
						t.Fatal("summary appeared on stdout")
					}
					output = string(read(t, summary))
				}
				if strings.Contains(output+stderr.String(), "PRIVATE_VALUE") {
					t.Fatal("input leaked")
				}
				if test.code != 0 {
					if output != "" || !strings.Contains(stderr.String(), test.reason) {
						t.Errorf("unexpected tool error: %s", stderr.String())
					}
					return
				}
				if !strings.Contains(output, test.reason) || strings.Contains(output, "**Action**") != (test.reason != "No failed checks") {
					t.Fatalf("missing %s in review", test.reason)
				}
			})
		}
	}
}
