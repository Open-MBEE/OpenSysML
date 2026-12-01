package hygiene

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestReleaseBuildsEveryAssetTheWasmPackageShips fails when the tagged release or the nightly
// build leaves out a file @openmbee/opensysml-wasm packs, which stops the package build.
func TestReleaseBuildsEveryAssetTheWasmPackageShips(t *testing.T) {
	packager, err := os.ReadFile("../../client/node/scripts/build-platform-packages.mjs")
	if err != nil {
		t.Fatal(err)
	}
	_, list, found := strings.Cut(string(packager), "function buildWasmPackage(args) {\n  const assets = [")
	if !found {
		t.Fatal("build-platform-packages.mjs no longer lists the WebAssembly package's assets")
	}
	list, _, _ = strings.Cut(list, "];")
	assets := regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(list, -1)
	if len(assets) == 0 {
		t.Fatal("the WebAssembly package lists no asset")
	}
	script, err := os.ReadFile("../../scripts/build-release-artifacts.sh")
	if err != nil {
		t.Fatal(err)
	}
	config := loadCircleConfig(t)
	binaries := runSteps(t, config.Jobs["build-release-binaries"].Steps)
	manifest := runSteps(t, config.Jobs["build-release"].Steps)
	move := stepIndex(binaries, "make build-release-wasm", "dist/wasm/")
	sidecars := stepIndex(manifest, "cd wasm && for f in ", `sha256sum "$f" > "$f.sha256"`)
	if move < 0 || sidecars < 0 {
		t.Fatalf("the release no longer moves the WebAssembly assets (step %d) or writes their sidecars (step %d)", move, sidecars)
	}
	for _, match := range assets {
		asset := match[1]
		if !strings.Contains(binaries[move].Command, "bin/wasm/release/"+asset+" ") {
			t.Errorf("build-release-binaries does not move %s into dist/wasm", asset)
		}
		for what, command := range map[string]string{"build-release": manifest[sidecars].Command, "build-release-artifacts.sh": string(script)} {
			if !regexp.MustCompile(`cd wasm && for f in [^;]*\b` + regexp.QuoteMeta(asset) + `[ ;]`).MatchString(command) {
				t.Errorf("%s writes no .sha256 sidecar for %s", what, asset)
			}
			if !regexp.MustCompile(`cd wasm && sha256sum [^>]*\b` + regexp.QuoteMeta(asset) + ` `).MatchString(command) {
				t.Errorf("%s does not list %s in SHA256SUMS.txt", what, asset)
			}
		}
	}
}
