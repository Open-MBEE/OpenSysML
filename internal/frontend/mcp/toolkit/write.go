package toolkit

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// savedFileMode is the permission a saved file that did not exist yet is
// created with: readable like any document the user writes, as a model is no secret.
const savedFileMode = 0o644

// privateFileMode is the permission for new witness files, matching analysis.WriteWitness.
const privateFileMode = 0o600

// Target is the file a write to path reaches, relative to Real: path with its
// symlinks resolved, re-checked now since a link may have been repointed since.
func (r Root) Target(path string) (string, error) {
	res, err := r.Resolve(path)
	if err != nil {
		return "", err
	}
	return filepath.Rel(r.Real, res.Real)
}

// WriteFile replaces the regular file path names with content through an os.Root
// at Real, so a link repointed out of the root cannot carry the write outside it.
func (r Root) WriteFile(path string, content []byte) (replaced bool, err error) {
	return r.writeFile(path, content, savedFileMode, false)
}

// WriteFileCreateDir writes a 0600 file inside the root, creating missing parent
// directories through os.Root and replacing any leaf symlink rather than following it.
func (r Root) WriteFileCreateDir(path string, content []byte) error {
	_, err := r.writeFile(path, content, privateFileMode, true)
	return err
}

func (r Root) targetParent(path string) (string, error) {
	clean := filepath.Clean(path)
	base := filepath.Base(clean)
	if base == "" || base == "." || base == ".." {
		return "", fmt.Errorf("cannot write %s: invalid file name", path)
	}
	parentRes, err := r.Resolve(filepath.Dir(clean))
	if err != nil {
		return "", err
	}
	dirRel, err := filepath.Rel(r.Real, parentRes.Real)
	if err != nil {
		return "", err
	}
	return filepath.Join(dirRel, base), nil
}

func (r Root) writeFile(path string, content []byte, created os.FileMode, replaceLeaf bool) (replaced bool, err error) {
	var name string
	if replaceLeaf {
		name, err = r.targetParent(path)
	} else {
		name, err = r.Target(path)
	}
	if err != nil {
		return false, err
	}
	root, err := os.OpenRoot(r.Real)
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()
	if replaceLeaf {
		if dir := filepath.Dir(name); dir != "." {
			if err := root.MkdirAll(dir, 0o750); err != nil {
				return false, fmt.Errorf("cannot write %s: %w", path, err)
			}
		}
	}
	var info fs.FileInfo
	if replaceLeaf {
		info, err = root.Lstat(name)
	} else {
		info, err = root.Stat(name)
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return false, fmt.Errorf("cannot write %s: %w", path, err)
	case replaceLeaf && info.Mode()&os.ModeSymlink != 0:
		replaced = true
	case info.IsDir():
		return false, fmt.Errorf("cannot write %s: it is a directory", path)
	case !info.Mode().IsRegular():
		return false, fmt.Errorf("cannot write %s: it is not a regular file", path)
	default:
		replaced = true
	}
	err = WriteFile(root, name, content, created)
	if replaced && !replaceLeaf && errors.Is(err, fs.ErrPermission) {
		// The file is writable but its directory is not, so no temporary file
		// can be made beside it; the model is what the user wants saved.
		if writeThrough(root, name, content) == nil {
			return true, nil
		}
	}
	if err != nil {
		return false, fmt.Errorf("cannot write %s: %w", path, err)
	}
	return replaced, nil
}

// writeThrough truncates and rewrites name in place through root.
func writeThrough(root *os.Root, name string, content []byte) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// WriteFile replaces name, relative to root, with content atomically: a temporary
// file beside it is renamed over it. An existing file keeps its mode, a new one gets created.
func WriteFile(root *os.Root, name string, content []byte, created os.FileMode) error {
	mode := created
	if info, err := root.Lstat(name); err == nil && info.Mode().IsRegular() {
		mode = info.Mode().Perm()
	}
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(name), "."+export.TempStem(filepath.Base(name))+"."+hex.EncodeToString(suffix[:]))
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	// Without this the rename can reach the disk before the bytes do, which
	// after a crash leaves an empty file where the previous one was.
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Chmod(tmp, mode)
	}
	if err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}
