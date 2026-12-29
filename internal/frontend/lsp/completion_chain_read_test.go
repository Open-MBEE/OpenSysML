package lsp

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// After `u.`, completion offers a member exactly where the chain `u.member` resolves: each
// usage row of the pilot-graded fixtures is offered unless the pilot refuses its line.
func TestCompletionAfterAChainOffersWhatTheChainReads(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("..", "..", "check", "passes", "testdata", "chain_member_paths")
	row := regexp.MustCompile(`= (\w+)\.(\w+);$`)
	for _, name := range []string{"roles", "returns", "connect_ends", "generals"} {
		src, err := os.ReadFile(filepath.Join(dir, name+".sysml"))
		if err != nil {
			t.Fatal(err)
		}
		pilot, err := os.ReadFile(filepath.Join(dir, name+".pilot.txt"))
		if err != nil {
			t.Fatal(err)
		}
		refused := map[int]bool{}
		for _, line := range strings.Split(string(pilot), "\n") {
			if strings.Contains(line, "Couldn't resolve reference") {
				n, _ := strconv.Atoi(strings.Split(line, ":")[1])
				refused[n] = true
			}
		}
		lines := strings.Split(string(src), "\n")
		rows := 0
		for i, line := range lines {
			m := row.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			rows++
			t.Run(name+"/"+m[1]+"."+m[2], func(t *testing.T) {
				cut := strings.LastIndex(line, m[2]+";")
				before := strings.Join(lines[:i], "\n") + "\n" + line[:cut]
				text := before + ";\n" + strings.Join(lines[i+1:], "\n")
				if _, offered := completionAt(t, text, before)[m[2]]; offered == refused[i+1] {
					t.Errorf("%s offered = %t, the pilot refuses the chain = %t", m[2], offered, refused[i+1])
				}
			})
		}
		if rows == 0 {
			t.Errorf("%s holds no usage row", name)
		}
	}
}

// After a dot in a subsetting target, a member the usage reaches only through the chain is offered:
// `ref r :> a.x.y` validates, though `y` is not accessible from `r` directly.
func TestCompletionAfterADotInASubsettingTargetOffersAChainOnlyMember(t *testing.T) {
	t.Parallel()
	const before = "package P {\n\tpart def A { part x { part y; } }\n\tpart a : A;\n\tpart def B {\n\t\tref r :> a.x."
	if _, offered := completionAt(t, before+";\n\t}\n}\n", before)["y"]; !offered {
		t.Error("y is not offered after `ref r :> a.x.`")
	}
}

// After a chain through a feature valued by a body expression, the body's public members are
// offered, as the chain reads them, directly and through another feature valued by that one.
func TestCompletionAfterABodyValuedFeatureOffersTheBodysMembers(t *testing.T) {
	t.Parallel()
	const model = "package P {\n\tpart def V { part mount; }\n\tpart v : V {\n\t\tmount = { part pin; private part hidden; };\n\t\tviaOther = mount;\n\t}\n\tpart user {\n\t\t"
	for _, chain := range []string{"ref r :> v.mount.", "ref s :> v.viaOther."} {
		before := model + chain
		items := completionAt(t, before+";\n\t}\n}\n", before)
		if _, offered := items["pin"]; !offered {
			t.Errorf("pin is not offered after `%s`", chain)
		}
		if _, offered := items["hidden"]; offered {
			t.Errorf("the private hidden is offered after `%s`", chain)
		}
	}
}
