package hygiene

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

const cosignInstallScript = "scripts/ci-install-cosign.sh"

// The release, the nightly and the PyPI and NuGet workflows sign and verify one manifest
// format, so they pin one cosign: a bump that misses a file fails here.
func TestCosignIsPinnedAtOneVersionEverywhere(t *testing.T) {
	pins := map[string]*regexp.Regexp{
		"../../" + cosignInstallScript:              regexp.MustCompile(`(?m)^COSIGN_VERSION=(\S+)\s*$`),
		"../../.github/workflows/nightly.yml":       regexp.MustCompile(`cosign-release:\s*(\S+)`),
		"../../.github/workflows/release-pypi.yml":  regexp.MustCompile(`cosign-release:\s*(\S+)`),
		"../../.github/workflows/release-nuget.yml": regexp.MustCompile(`cosign-release:\s*(\S+)`),
	}
	exact := regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
	versions := map[string]string{}
	for path, pin := range pins {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		found := pin.FindAllStringSubmatch(string(raw), -1)
		if len(found) == 0 {
			t.Errorf("%s installs no pinned cosign, so the check would pass over nothing", path)
		}
		for _, match := range found {
			if !exact.MatchString(match[1]) {
				t.Errorf("%s pins cosign at %q, not an exact release", path, match[1])
			}
			versions[match[1]] = path
		}
	}
	if len(versions) > 1 {
		t.Errorf("cosign is pinned at more than one version: %v", versions)
	}
}

// A version names a release and a digest names its bytes: the binary that signs the
// release manifest is the one whose SHA-256 the install script records and checks.
func TestCircleCIInstallsCosignByDigest(t *testing.T) {
	raw, err := os.ReadFile("../../" + cosignInstallScript)
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	if !regexp.MustCompile(`(?m)^COSIGN_SHA256=[0-9a-f]{64}\s*$`).MatchString(script) {
		t.Errorf("%s records no SHA-256 for the release binary", cosignInstallScript)
	}
	download := strings.Index(script, `releases/download/$COSIGN_VERSION/cosign-linux-amd64"`)
	check := strings.Index(script, `echo "$COSIGN_SHA256  $download" | sha256sum --check --strict`)
	install := strings.Index(script, `"${install[@]}" "$download" "$destination"`)
	if download < 0 || check < download || install < check {
		t.Errorf("%s does not download the pinned release, check its digest and only then install it", cosignInstallScript)
	}

	config, err := os.ReadFile("../../.circleci/config.yml")
	if err != nil {
		t.Fatal(err)
	}
	signs := regexp.MustCompile(`(?m)^\s*cosign sign-blob\b`).FindAllIndex(config, -1)
	if len(signs) == 0 {
		t.Fatal(".circleci/config.yml signs nothing with cosign, so the check would pass over nothing")
	}
	for _, sign := range signs {
		step := config[:sign[0]]
		step = step[strings.LastIndex(string(step), "- run:")+1:]
		if !regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(cosignInstallScript) + `\s*$`).Match(step) {
			t.Errorf(".circleci/config.yml signs with a cosign its step did not install through %s", cosignInstallScript)
		}
	}
	for path, found := range pinnedIn(t, regexp.MustCompile(`(sigstore/cosign/(?:v\d+/cmd/cosign@|releases/download/)\S*)`)) {
		t.Errorf("%s fetches cosign itself (%v); %s holds the one digest", path, found, cosignInstallScript)
	}
}
