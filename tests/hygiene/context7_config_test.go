package hygiene

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// context7.json at the repository root tells Context7 which pages to index for
// coding agents. Context7 skips a field or entry it cannot use without failing
// the parse, so a mistake here is caught only by these checks.
const (
	context7Config = "context7.json"
	context7Schema = "tests/hygiene/testdata/context7/context7.schema.json"
)

type context7File struct {
	Schema            string              `json:"$schema"`
	ProjectTitle      string              `json:"projectTitle"`
	Description       string              `json:"description"`
	Folders           []string            `json:"folders"`
	ExcludeFolders    []string            `json:"excludeFolders"`
	ExcludeFiles      []string            `json:"excludeFiles"`
	IncludeExtensions []string            `json:"includeExtensions"`
	Rules             []string            `json:"rules"`
	PreviousVersions  []map[string]string `json:"previousVersions"`
}

func loadContext7Config(t *testing.T) (context7File, string) {
	t.Helper()
	raw := readRepoFile(t, context7Config)
	var config context7File
	decoder := json.NewDecoder(bytes.NewReader([]byte(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		t.Fatalf("parse %s: %v", context7Config, err)
	}
	return config, raw
}

func TestContext7ConfigSatisfiesThePublishedSchema(t *testing.T) {
	config, raw := loadContext7Config(t)
	schemaRaw := readRepoFile(t, context7Schema)
	var schemaID struct {
		ID string `json:"$id"`
	}
	if err := json.Unmarshal([]byte(schemaRaw), &schemaID); err != nil {
		t.Fatalf("parse %s: %v", context7Schema, err)
	}
	if config.Schema != schemaID.ID {
		t.Fatalf("%s names schema %q but the vendored copy is %q; update both together", context7Config, config.Schema, schemaID.ID)
	}
	schemaDoc, err := jsonschema.UnmarshalJSON(strings.NewReader(schemaRaw))
	if err != nil {
		t.Fatalf("decode %s: %v", context7Schema, err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource(schemaID.ID, schemaDoc); err != nil {
		t.Fatalf("add schema resource: %v", err)
	}
	schema, err := compiler.Compile(schemaID.ID)
	if err != nil {
		t.Fatalf("compile %s: %v", context7Schema, err)
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("decode %s: %v", context7Config, err)
	}
	if err := schema.Validate(doc); err != nil {
		t.Fatalf("%s does not satisfy %s:\n%v", context7Config, config.Schema, err)
	}
}

// A folder that was renamed or removed silently drops out of the index, and an
// exclusion that matches nothing lets what it was written for back in.
func TestContext7ConfigNamesPathsThatExist(t *testing.T) {
	config, _ := loadContext7Config(t)
	if len(config.Folders) == 0 {
		t.Fatalf("%s lists no folders, so Context7 would index the whole repository", context7Config)
	}
	for _, folder := range append(append([]string{}, config.Folders...), config.ExcludeFolders...) {
		info, err := os.Stat(filepath.Join("../..", filepath.FromSlash(folder)))
		if err != nil || !info.IsDir() {
			t.Errorf("%s names %q, which is not a directory of the repository", context7Config, folder)
		}
	}
	for _, excluded := range config.ExcludeFolders {
		inside := false
		for _, folder := range config.Folders {
			inside = inside || strings.HasPrefix(excluded, folder+"/")
		}
		if !inside {
			t.Errorf("%s excludes %q, which no listed folder contains", context7Config, excluded)
		}
	}

	wanted := map[string]bool{}
	for _, name := range config.ExcludeFiles {
		wanted[name] = false
	}
	for _, folder := range append([]string{"."}, config.Folders...) {
		root := filepath.Join("../..", filepath.FromSlash(folder))
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && path != root && folder == "." {
				return filepath.SkipDir
			}
			if _, ok := wanted[entry.Name()]; ok && !entry.IsDir() {
				wanted[entry.Name()] = true
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", folder, err)
		}
	}
	for name, found := range wanted {
		if !found {
			t.Errorf("%s excludes file %q, which no indexed folder holds", context7Config, name)
		}
	}
}
