package hygiene

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// runReleaseGate runs the gate against a stand-in gh answering `release view` with the given
// lines (the draft flag, then one uploaded asset each) and `release download` with the manifest.
func runReleaseGate(t *testing.T, view, manifest string) (string, error) {
	t.Helper()
	const commit = "0123456789abcdef0123456789abcdef01234567"
	script, err := filepath.Abs("../../scripts/wait-for-release-gate.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	gh := `#!/bin/sh
case "$1 $2" in
  'release view') cat "$GATE_TEST_DIR/view" ;;
  'release download') cat "$GATE_TEST_DIR/manifest" ;;
  'api repos/'*) echo ` + commit + ` ;;
  *) echo "unexpected gh $*" >&2; exit 1 ;;
esac
`
	for name, text := range map[string]string{"gh": gh, "view": view, "manifest": manifest} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o700); err != nil { // #nosec G306 -- the stand-in gh must be executable
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", script, "v1.2.3", commit) // #nosec G204 -- a script of this repository
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GATE_TEST_DIR="+dir, "GH_REPO=Example/Repo", "RELEASE_GATE_TIMEOUT=0", "RELEASE_GATE_INTERVAL=0")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestReleaseGateWaitsForEveryListedAsset fails when the gate passes a draft release or one
// missing a file its manifest lists: the publishing workflows download them next.
func TestReleaseGateWaitsForEveryListedAsset(t *testing.T) {
	const manifest = "aa11  opensysml-1.2.3-py3-none-any.whl\nbb22  opensysml-1.2.3.tar.gz\ncc33 *sysml-grpc-linux-amd64\n"
	const assets = "SHA256SUMS.txt\nSHA256SUMS.txt.bundle\nopensysml-1.2.3-py3-none-any.whl\nopensysml-1.2.3.tar.gz\nsysml-grpc-linux-amd64\nprovenance.intoto.json\n"
	for _, tc := range []struct{ name, view, manifest, refusal string }{
		{"signature alone", "draft=false\nSHA256SUMS.txt.bundle\n", manifest, "no SHA256SUMS.txt yet"},
		{"no signature", "draft=false\n" + strings.Replace(assets, "SHA256SUMS.txt.bundle\n", "", 1), manifest, "no SHA256SUMS.txt.bundle yet"},
		{"draft", "draft=true\n" + assets, manifest, "still a draft"},
		{"wheel not uploaded", "draft=false\n" + strings.Replace(assets, "opensysml-1.2.3-py3-none-any.whl\n", "", 1), manifest, "opensysml-1.2.3-py3-none-any.whl"},
		{"binary-mode entry not uploaded", "draft=false\n" + strings.Replace(assets, "sysml-grpc-linux-amd64\n", "", 1), manifest, "sysml-grpc-linux-amd64"},
		{"a longer name is not the listed one", "draft=false\n" + strings.Replace(assets, "opensysml-1.2.3.tar.gz\n", "jupyter_opensysml-1.2.3.tar.gz\n", 1), manifest, "opensysml-1.2.3.tar.gz"},
		{"empty manifest", "draft=false\n" + assets, "", "cannot be read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runReleaseGate(t, tc.view, tc.manifest)
			if err == nil {
				t.Fatalf("the gate passed an incomplete release:\n%s", out)
			}
			if !strings.Contains(out, tc.refusal) {
				t.Errorf("the refusal does not say %q:\n%s", tc.refusal, out)
			}
		})
	}
	if out, err := runReleaseGate(t, "draft=false\n"+assets, manifest); err != nil {
		t.Errorf("the gate refused a complete release: %v\n%s", err, out)
	}
}

// TestCircleCIUploadsTheManifestSignatureLast fails when the tag pipeline uploads the
// signature, which the gate reads as "published", with the other assets rather than after them.
func TestCircleCIUploadsTheManifestSignatureLast(t *testing.T) {
	raw, err := os.ReadFile("../../.circleci/config.yml")
	if err != nil {
		t.Fatal(err)
	}
	step := regexp.MustCompile(`(?s)name: Publish Release on GitHub\n.*?\n      - when:`).FindString(string(raw))
	if step == "" {
		t.Fatal("the publish-github-release job no longer has its Publish Release on GitHub step")
	}
	uploads := regexp.MustCompile(`(?s)\n\s+ghr -t .*?\n\s+(dist/\S+)\n`).FindAllStringSubmatch(step, -1)
	if len(uploads) != 2 || uploads[0][1] != "dist/release/" || uploads[1][1] != "dist/SHA256SUMS.txt.bundle" {
		t.Fatalf("the step uploads %v, want dist/release/ and then dist/SHA256SUMS.txt.bundle alone", uploads)
	}
	if regexp.MustCompile(`(?m)^\s*mv [^#\n]*SHA256SUMS\.txt\.bundle[^\n]* dist/release/`).MatchString(step) {
		t.Error("the step moves SHA256SUMS.txt.bundle into dist/release/, so it is uploaded with the other assets")
	}
}
