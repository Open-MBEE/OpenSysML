package project_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/project"
)

// symlinkProject writes a project directory with one model file of its own and
// returns it with the directory beside it, which the project may not read.
func symlinkProject(t *testing.T) (proj, outside string) {
	t.Helper()
	root := t.TempDir()
	proj, outside = filepath.Join(root, "proj"), filepath.Join(root, "outside")
	writeTree(t, proj, map[string]string{
		".project.json": `{"name":"P","version":"1.0.0"}`,
		"Own.sysml":     "package P { part def A; }\n",
	})
	writeTree(t, outside, map[string]string{
		"Outside.sysml":    "package Outside { part def O; }\n",
		"sub/Nested.sysml": "package Nested { part def N; }\n",
	})
	return proj, outside
}

func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func bundledNames(t *testing.T, dir string) []string {
	t.Helper()
	archive, _, err := project.Bundle(dir)
	if err != nil {
		t.Fatalf("Bundle(%s): %v", dir, err)
	}
	a, err := project.ParseArchive("p.kpar", archive)
	if err != nil {
		t.Fatal(err)
	}
	return a.Names()
}

// A model file or directory linked from inside the project directory is a
// member, as it is a file of the loaded project, where it was left out without a word.
func TestBundleFollowsLinksInsideTheProject(t *testing.T) {
	proj, _ := symlinkProject(t)
	// Hidden, so neither is a member under its own path.
	writeTree(t, proj, map[string]string{
		".store/Shared.sysml":    "package Shared { part def S; }\n",
		".store/more/Deep.sysml": "package Deep { part def D; }\n",
	})
	symlink(t, filepath.Join(proj, ".store", "Shared.sysml"), filepath.Join(proj, "Linked.sysml"))
	symlink(t, filepath.Join(proj, ".store", "more"), filepath.Join(proj, "linked"))
	// A link back to a directory it is under ends the walk there.
	symlink(t, filepath.Join(proj, ".store", "more"), filepath.Join(proj, ".store", "more", "loop"))

	got := bundledNames(t, proj)
	want := []string{".meta.json", ".project.json", "Linked.sysml", "Own.sysml", "linked/Deep.sysml"}
	if !slices.Equal(got, want) {
		t.Fatalf("archive members are %v, want %v", got, want)
	}
}

// A link leading outside the project directory is refused by name, so an
// archive never carries a file the directory does not hold, nor drops one silently.
func TestBundleRefusesLinksLeadingOutsideTheProject(t *testing.T) {
	for _, tc := range []struct{ name, target, link string }{
		{"file", "Outside.sysml", "Linked.sysml"},
		{"directory", "sub", "linked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proj, outside := symlinkProject(t)
			symlink(t, filepath.Join(outside, tc.target), filepath.Join(proj, tc.link))
			files, err := project.ModelFiles(proj)
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 2 {
				t.Fatalf("the project loads %v, want its own file and the linked one", files)
			}
			_, _, err = project.Bundle(proj)
			if err == nil || !strings.Contains(err.Error(), tc.link) || !strings.Contains(err.Error(), "resolves outside") {
				t.Fatalf("Bundle = %v, want a refusal naming %s as resolving outside", err, tc.link)
			}
		})
	}
}

// Links the archive has no member for are not its concern: a dangling one, and
// one to a file that is no model file.
func TestBundleIgnoresLinksThatNameNoMember(t *testing.T) {
	proj, outside := symlinkProject(t)
	writeTree(t, outside, map[string]string{"notes.txt": "notes\n"})
	symlink(t, filepath.Join(outside, "Missing.sysml"), filepath.Join(proj, "Dangling.sysml"))
	symlink(t, filepath.Join(outside, "notes.txt"), filepath.Join(proj, "notes.txt"))
	got := bundledNames(t, proj)
	if want := []string{".meta.json", ".project.json", "Own.sysml"}; !slices.Equal(got, want) {
		t.Fatalf("archive members are %v, want %v", got, want)
	}
}

// A project directory reached through a link bundles as the directory it names,
// where the walk stopped at the link and the archive came out empty.
func TestBundleFollowsASymlinkedProjectDirectory(t *testing.T) {
	proj, _ := symlinkProject(t)
	link := filepath.Join(filepath.Dir(proj), "link")
	symlink(t, proj, link)
	got := bundledNames(t, link)
	if want := []string{".meta.json", ".project.json", "Own.sysml"}; !slices.Equal(got, want) {
		t.Fatalf("archive members are %v, want %v", got, want)
	}
}

// A directory linked twice is a member under both paths, so the archive is judged
// as the loaded project is and neither path is left out without a word.
func TestBundleReportsADirectoryLinkedTwice(t *testing.T) {
	proj, _ := symlinkProject(t)
	writeTree(t, proj, map[string]string{".store/Deep.sysml": "package Deep { part def D; }\n"})
	symlink(t, filepath.Join(proj, ".store"), filepath.Join(proj, "one"))
	symlink(t, filepath.Join(proj, ".store"), filepath.Join(proj, "two"))
	_, _, err := project.Bundle(proj)
	if err == nil || !strings.Contains(err.Error(), "one/Deep.sysml and two/Deep.sysml both declare Deep") {
		t.Fatalf("Bundle = %v, want the two paths reported as declaring Deep twice", err)
	}
}

// A project directory named by a relative path bundles a link with an absolute
// target inside it: both are compared resolved and absolute.
func TestBundleFollowsAnAbsoluteLinkUnderARelativeProjectPath(t *testing.T) {
	proj, _ := symlinkProject(t)
	writeTree(t, proj, map[string]string{".store/Shared.sysml": "package Shared { part def S; }\n"})
	symlink(t, filepath.Join(proj, ".store", "Shared.sysml"), filepath.Join(proj, "Linked.sysml"))
	t.Chdir(filepath.Dir(proj))
	got := bundledNames(t, "proj")
	if want := []string{".meta.json", ".project.json", "Linked.sysml", "Own.sysml"}; !slices.Equal(got, want) {
		t.Fatalf("archive members are %v, want %v", got, want)
	}
}

// A hidden link is no member, so one whose target cannot be read does not stop the bundle.
func TestBundleIgnoresAHiddenLinkItCannotFollow(t *testing.T) {
	proj, _ := symlinkProject(t)
	// A link to itself cannot be resolved, and not for want of a target.
	symlink(t, ".self", filepath.Join(proj, ".self"))
	got := bundledNames(t, proj)
	if want := []string{".meta.json", ".project.json", "Own.sysml"}; !slices.Equal(got, want) {
		t.Fatalf("archive members are %v, want %v", got, want)
	}
}
