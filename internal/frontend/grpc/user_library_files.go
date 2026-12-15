package grpc

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

const (
	maxUserLibraryFileBytes  int64 = 16 << 20
	maxUserLibraryTotalBytes int64 = 64 << 20
)

// readUserLibrary loads supported documents beneath path in stable relative-name order.
func readUserLibrary(path string) ([]sourceInput, error) {
	return readUserLibraryWithLimits(path, maxUserLibraryFileBytes, maxUserLibraryTotalBytes)
}

func readUserLibraryWithLimits(path string, maxFileBytes, maxTotalBytes int64) ([]sourceInput, error) {
	if path == "" {
		return nil, fmt.Errorf("user library path is empty")
	}
	if maxFileBytes <= 0 || maxTotalBytes <= 0 {
		return nil, fmt.Errorf("user library byte limits must be positive")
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

	names, err := userLibraryFileNames(root.FS(), path, maxFileBytes, maxTotalBytes)
	if err != nil {
		return nil, err
	}
	inputs := make([]sourceInput, 0, len(names))
	var totalBytes int64
	for _, name := range names {
		limit := min(maxFileBytes, maxTotalBytes-totalBytes)
		content, err := readUserLibraryFile(root, name, limit)
		if err != nil {
			return nil, fmt.Errorf("read user library file %q: %w", filepath.ToSlash(name), err)
		}
		totalBytes += int64(len(content))
		kind, language := userLibraryLanguage(name)
		inputs = append(inputs, sourceInput{
			name: filepath.ToSlash(name), language: language, content: string(content), kind: kind,
		})
	}
	return inputs, nil
}

func userLibraryFileNames(tree fs.FS, displayPath string, maxFileBytes, maxTotalBytes int64) ([]string, error) {
	var names []string
	var totalBytes int64
	err := fs.WalkDir(tree, ".", func(filePath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !supportedUserLibraryExtension(entry.Name()) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("user library document %q is not a regular file", filePath)
		}
		if info.Size() > maxFileBytes {
			return fmt.Errorf("user library file %q exceeds the %d byte per-file limit", filePath, maxFileBytes)
		}
		if info.Size() > maxTotalBytes-totalBytes {
			return fmt.Errorf("user library exceeds the %d byte total limit", maxTotalBytes)
		}
		totalBytes += info.Size()
		names = append(names, filePath)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk user library %q: %w", displayPath, err)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("user library %q contains no .sysml or .kerml documents", displayPath)
	}
	sort.Strings(names)
	return names, nil
}

func supportedUserLibraryExtension(name string) bool {
	extension := strings.ToLower(filepath.Ext(name))
	return extension == ".sysml" || extension == ".kerml"
}

func readUserLibraryFile(root *os.Root, name string, maxBytes int64) ([]byte, error) {
	file, err := root.OpenFile(filepath.FromSlash(name), userLibraryReadFlags, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("exceeds the %d byte read limit", maxBytes)
	}
	content, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > maxBytes {
		return nil, fmt.Errorf("grew beyond the %d byte read limit", maxBytes)
	}
	return content, nil
}

func userLibraryLanguage(name string) (source.Kind, string) {
	if strings.EqualFold(filepath.Ext(name), ".kerml") {
		return source.KindKerML, "kerml"
	}
	return source.KindSysML, "sysml"
}
