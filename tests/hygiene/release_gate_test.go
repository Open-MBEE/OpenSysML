package hygiene

import (
	"crypto/sha256"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// bundleSigning is a Sigstore bundle, cut to what the gate reads, whose signature is over signed.
func bundleSigning(signed string) string {
	digest := sha256.Sum256([]byte(signed))
	return `{"mediaType": "application/vnd.dev.sigstore.bundle.v0.3+json", "verificationMaterial": {"tlogEntries": [{"logId": {"keyId": "wNI9"}}]}, ` +
		`"messageSignature": {"messageDigest": {"algorithm": "SHA2_256", "digest": "` + base64.StdEncoding.EncodeToString(digest[:]) + `"}, "signature": "MEUC"}}` + "\n"
}

// runReleaseGate runs the gate against a stand-in gh answering `release view` with the given
// lines (the draft flag, then one uploaded asset each) and `release download` with the manifest
// and a signature over it.
func runReleaseGate(t *testing.T, view, manifest string) (string, error) {
	t.Helper()
	return runReleaseGateWithBundle(t, view, manifest, bundleSigning(manifest))
}

func runReleaseGateWithBundle(t *testing.T, view, manifest, bundle string) (string, error) {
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
  'release download')
    [ "$4" = --pattern ] && [ "$6" = --output ] || { echo "unexpected gh $*" >&2; exit 1; }
    case "$5" in
      SHA256SUMS.txt) cat "$GATE_TEST_DIR/manifest" >"$7" ;;
      SHA256SUMS.txt.bundle) cat "$GATE_TEST_DIR/bundle" >"$7" ;;
      *) echo "unexpected gh $*" >&2; exit 1 ;;
    esac ;;
  'api repos/'*) echo ` + commit + ` ;;
  *) echo "unexpected gh $*" >&2; exit 1 ;;
esac
`
	for name, text := range map[string]string{"gh": gh, "view": view, "manifest": manifest, "bundle": bundle} {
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

// TestReleaseGateWaitsForTheSignatureOverItsManifest fails when the gate passes a release whose
// signature is not over the SHA256SUMS.txt it holds: a rebuilt tag replaces its assets one by one,
// and the publishing workflows verify that signature next.
func TestReleaseGateWaitsForTheSignatureOverItsManifest(t *testing.T) {
	const manifest = "aa11  opensysml-1.2.3-py3-none-any.whl\n"
	const view = "draft=false\nSHA256SUMS.txt\nSHA256SUMS.txt.bundle\nopensysml-1.2.3-py3-none-any.whl\n"
	sha512 := strings.Replace(bundleSigning(manifest), "SHA2_256", "SHA2_512", 1)
	for _, tc := range []struct{ name, bundle, refusal string }{
		{"the previous build's signature", bundleSigning("ff00  opensysml-1.2.3-py3-none-any.whl\n"), "not the SHA256SUMS.txt it holds"},
		{"a manifest differing in its last newline", bundleSigning(strings.TrimSuffix(manifest, "\n")), "not the SHA256SUMS.txt it holds"},
		{"another digest algorithm", sha512, "signs no SHA-256 digest"},
		{"not a bundle", "Not Found\n", "signs no SHA-256 digest"},
		{"empty", "", "signs no SHA-256 digest"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := runReleaseGateWithBundle(t, view, manifest, tc.bundle)
			if err == nil {
				t.Fatalf("the gate passed a release whose signature is not over its manifest:\n%s", out)
			}
			if !strings.Contains(out, tc.refusal) {
				t.Errorf("the refusal does not say %q:\n%s", tc.refusal, out)
			}
		})
	}
	pretty := strings.NewReplacer(`{"`, "{\n  \"", `, "`, ",\n  \"").Replace(bundleSigning(manifest))
	for name, bundle := range map[string]string{"one line": bundleSigning(manifest), "indented": pretty} {
		if out, err := runReleaseGateWithBundle(t, view, manifest, bundle); err != nil {
			t.Errorf("the gate refused a release signed over its manifest (%s bundle): %v\n%s", name, err, out)
		}
	}
}

// TestCircleCIUploadsTheSignatureWithItsManifest fails when the tag pipeline uploads the release
// in more than one ghr call or leaves the signature out of it: ghr publishes a new release when a
// call ends, so a second call would leave the release public without its signature in between.
func TestCircleCIUploadsTheSignatureWithItsManifest(t *testing.T) {
	raw, err := os.ReadFile("../../.circleci/config.yml")
	if err != nil {
		t.Fatal(err)
	}
	step := regexp.MustCompile(`(?s)name: Publish Release on GitHub\n.*?\n      - when:`).FindString(string(raw))
	if step == "" {
		t.Fatal("the publish-github-release job no longer has its Publish Release on GitHub step")
	}
	uploads := regexp.MustCompile(`(?s)\n\s+ghr -t .*?\n\s+(dist/\S+)\n`).FindAllStringSubmatch(step, -1)
	if len(uploads) != 1 || uploads[0][1] != "dist/release/" {
		t.Fatalf("the step uploads %v, want dist/release/ in one call", uploads)
	}
	for _, name := range []string{"SHA256SUMS.txt", "SHA256SUMS.txt.bundle"} {
		if !regexp.MustCompile(`(?m)^\s*mv [^#\n]*dist/` + regexp.QuoteMeta(name) + `( [^\n]*)? dist/release/$`).MatchString(step) {
			t.Errorf("the step does not move %s into dist/release/, so the release is published without it", name)
		}
	}
}
