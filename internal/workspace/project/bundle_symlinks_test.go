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

// The same holds when the relative path is itself a link to the project directory.
func TestBundleFollowsAnAbsoluteLinkUnderARelativeLinkedProjectPath(t *testing.T) {
	proj, _ := symlinkProject(t)
	writeTree(t, proj, map[string]string{".store/Shared.sysml": "package Shared { part def S; }\n"})
	symlink(t, filepath.Join(proj, ".store", "Shared.sysml"), filepath.Join(proj, "Linked.sysml"))
	symlink(t, "proj", filepath.Join(filepath.Dir(proj), "alias"))
	t.Chdir(filepath.Dir(proj))
	got := bundledNames(t, "alias")
	if want := []string{".meta.json", ".project.json", "Linked.sysml", "Own.sysml"}; !slices.Equal(got, want) {
		t.Fatalf("archive members are %v, want %v", got, want)
	}
}

// unreadableDir returns a directory holding file f that the test cannot enter.
func unreadableDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "noaccess")
	writeTree(t, dir, map[string]string{"f": "package F {}\n"})
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // #nosec G302 -- restored so the directory can be removed.
	if _, err := os.Stat(filepath.Join(dir, "f")); err == nil {
		t.Skip("the directory stays readable, as it does for root")
	}
	return dir
}

// A link that names no member is passed over before it is followed, so one
// that cannot be followed does not stop the bundle.
func TestBundleIgnoresLinksItNeedNotFollow(t *testing.T) {
	cases := map[string]func(t *testing.T, proj string){
		"a hidden link to itself": func(t *testing.T, proj string) {
			symlink(t, ".selfloop", filepath.Join(proj, ".selfloop"))
		},
		"a hidden link into an unreadable directory": func(t *testing.T, proj string) {
			symlink(t, filepath.Join(unreadableDir(t), "f"), filepath.Join(proj, ".hidden_link"))
		},
		"a link to itself that is no model file": func(t *testing.T, proj string) {
			symlink(t, "readme.txt", filepath.Join(proj, "readme.txt"))
		},
		"a link into an unreadable directory that is no model file": func(t *testing.T, proj string) {
			symlink(t, filepath.Join(unreadableDir(t), "f"), filepath.Join(proj, "notes.txt"))
		},
	}
	for name, plant := range cases {
		t.Run(name, func(t *testing.T) {
			proj, _ := symlinkProject(t)
			plant(t, proj)
			got := bundledNames(t, proj)
			if want := []string{".meta.json", ".project.json", "Own.sysml"}; !slices.Equal(got, want) {
				t.Fatalf("archive members are %v, want %v", got, want)
			}
		})
	}
}

// A link named as a model file that cannot be followed is refused by name: the
// archive would otherwise silently lack a file the project appears to hold.
func TestBundleRefusesAModelLinkItCannotFollow(t *testing.T) {
	cases := map[string]func(t *testing.T, proj string){
		"to itself": func(t *testing.T, proj string) {
			symlink(t, "Loop.sysml", filepath.Join(proj, "Loop.sysml"))
		},
		"into an unreadable directory": func(t *testing.T, proj string) {
			symlink(t, filepath.Join(unreadableDir(t), "f"), filepath.Join(proj, "Loop.sysml"))
		},
	}
	for name, plant := range cases {
		t.Run(name, func(t *testing.T) {
			proj, _ := symlinkProject(t)
			plant(t, proj)
			_, _, err := project.Bundle(proj)
			if err == nil || !strings.Contains(err.Error(), "Loop.sysml is a link the archive cannot follow") {
				t.Fatalf("Bundle = %v, want a refusal naming Loop.sysml", err)
			}
		})
	}
}

// A .meta.json that is a link follows the rule of every other member: read
// when it stays inside the project, refused by name when it leads outside.
func TestBundleConfinesALinkedMetaFile(t *testing.T) {
	const meta = `{"index":{"P":"Own.sysml"},"created":"2026-01-01T00:00:00Z"}`
	t.Run("inside", func(t *testing.T) {
		proj, _ := symlinkProject(t)
		writeTree(t, proj, map[string]string{".store/meta.json": meta})
		symlink(t, filepath.Join(".store", "meta.json"), filepath.Join(proj, ".meta.json"))
		got := bundledNames(t, proj)
		if want := []string{".meta.json", ".project.json", "Own.sysml"}; !slices.Equal(got, want) {
			t.Fatalf("archive members are %v, want %v", got, want)
		}
	})
	t.Run("outside", func(t *testing.T) {
		proj, outside := symlinkProject(t)
		writeTree(t, outside, map[string]string{"meta.json": meta})
		symlink(t, filepath.Join(outside, "meta.json"), filepath.Join(proj, ".meta.json"))
		_, _, err := project.Bundle(proj)
		if err == nil || !strings.Contains(err.Error(), ".meta.json is a link the archive cannot follow") {
			t.Fatalf("Bundle = %v, want a refusal naming .meta.json", err)
		}
	})
}

// A project directory with a .meta.json bundles under a relative path, the working
// directory included: its recorded files are read under the directory's absolute path.
func TestBundleReadsRecordedFilesUnderARelativeProjectPath(t *testing.T) {
	for name, path := range map[string]string{"a relative directory": "proj", "the working directory": "."} {
		t.Run(name, func(t *testing.T) {
			proj, _ := symlinkProject(t)
			writeTree(t, proj, map[string]string{
				".meta.json": `{"index":{"P":"Own.sysml"},"created":"2026-01-01T00:00:00Z"}`,
			})
			t.Chdir(filepath.Dir(proj))
			if path == "." {
				t.Chdir(proj)
			}
			got := bundledNames(t, path)
			if want := []string{".meta.json", ".project.json", "Own.sysml"}; !slices.Equal(got, want) {
				t.Fatalf("archive members are %v, want %v", got, want)
			}
		})
	}
}
