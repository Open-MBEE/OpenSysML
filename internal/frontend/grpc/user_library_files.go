package grpc

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// readUserLibrary loads supported documents beneath path in stable relative-name order.
func readUserLibrary(path string) ([]sourceInput, error) {
	if path == "" {
		return nil, fmt.Errorf("user library path is empty")
	}
	rootPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve user library %q: %w", path, err)
	}
	rootPath, err = filepath.EvalSymlinks(rootPath)
	if err != nil {
		return nil, fmt.Errorf("resolve user library %q: %w", path, err)
	}
	info, err := os.Stat(rootPath)
	if err != nil {
		return nil, fmt.Errorf("user library %q: %w", path, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("user library %q is not a directory", path)
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, fmt.Errorf("open user library %q: %w", path, err)
	}
	defer root.Close()

	var names []string
	err = filepath.WalkDir(rootPath, func(filePath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		extension := strings.ToLower(filepath.Ext(entry.Name()))
		if extension != ".sysml" && extension != ".kerml" {
			return nil
		}
		relative, err := filepath.Rel(rootPath, filePath)
		if err != nil || !filepath.IsLocal(relative) {
			return fmt.Errorf("user library file %q is outside the library directory", filePath)
		}
		names = append(names, relative)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk user library %q: %w", path, err)
	}
	sort.Slice(names, func(i, j int) bool { return filepath.ToSlash(names[i]) < filepath.ToSlash(names[j]) })
	if len(names) == 0 {
		return nil, fmt.Errorf("user library %q contains no .sysml or .kerml documents", path)
	}

	inputs := make([]sourceInput, 0, len(names))
	for _, name := range names {
		content, err := root.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("read user library file %q: %w", filepath.ToSlash(name), err)
		}
		kind := source.KindSysML
		language := "sysml"
		if strings.EqualFold(filepath.Ext(name), ".kerml") {
			kind = source.KindKerML
			language = "kerml"
		}
		inputs = append(inputs, sourceInput{
			name: filepath.ToSlash(name), language: language, content: string(content), kind: kind,
		})
	}
	return inputs, nil
}
