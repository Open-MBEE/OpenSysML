package export

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

// newFileMode is the permission a model that did not exist yet is created with:
// readable like any other document the user writes, since a model is not a
// secret. A file that does exist keeps the permissions it has.
const newFileMode = 0o644

// maxTempStemBytes bounds the destination's name inside the temporary file's, so
// that with the dot, the separator and a random suffix of up to twelve bytes it
// still fits a 255-byte path component wherever the destination itself does.
const maxTempStemBytes = 240

// writeBufferBytes batches a streamed document's many small writes into few system calls.
const writeBufferBytes = 1 << 20

// WriteFile writes a converted model to path, reporting whether it replaced a
// file that was already there.
//
// A regular file is written atomically: the bytes go to a temporary file in the
// same directory, are flushed, and are renamed over the destination, so an
// interrupted write leaves the previous model intact rather than a truncated or
// empty one. An existing file keeps its permissions, and a symlink is written
// through rather than replaced.
//
// Anything that is not a regular file — a terminal, a pipe, /dev/null, a
// process substitution — is written directly, since there is no previous
// content to protect and replacing it by rename would destroy the pipe or
// device the user pointed at.
func WriteFile(path string, data []byte) (replaced bool, err error) {
	replaced, _, err = WriteFileFrom(path, bytesWriter(data))
	return replaced, err
}

// WriteFileFrom is WriteFile for output that write produces piece by piece, so a
// large document is never held whole; it also reports the bytes written.
func WriteFileFrom(path string, write func(io.Writer) error) (replaced bool, written int64, err error) {
	target, info, err := Destination(path)
	if err != nil {
		return false, 0, err
	}
	out := &producedWriter{write: write}
	switch {
	case info == nil:
		err = writeAtomic(path, target, newFileMode, out.run)
	case info.IsDir():
		return false, 0, fmt.Errorf("cannot write %s: it is a directory", path)
	case !info.Mode().IsRegular():
		err = writeHeld(path, target, 0, out)
	default:
		replaced = true
		err = writeAtomic(path, target, info.Mode().Perm(), out.run)
		if errors.Is(err, os.ErrPermission) && !out.started {
			// The file is writable but its directory is not, so the temporary file
			// cannot be created; the model is what the user wants saved.
			if writeHeld(path, target, os.O_TRUNC, out) == nil {
				return true, out.n, nil
			}
		}
	}
	if out.failed != nil {
		// What write could not produce is its own error, not a failure to write path.
		err = out.failed
	}
	return replaced && err == nil, out.n, err
}

func bytesWriter(data []byte) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	}
}

// producedWriter runs write over a destination, counting the bytes that reach it and
// keeping apart an error of write's own from one the destination returned.
type producedWriter struct {
	write   func(io.Writer) error
	w       io.Writer
	n       int64
	started bool
	ioErr   error
	failed  error
}

func (p *producedWriter) run(w io.Writer) error {
	p.started, p.w, p.n, p.ioErr, p.failed = true, w, 0, nil, nil
	err := p.write(p)
	if err != nil && p.ioErr == nil {
		p.failed = err
	}
	return err
}

func (p *producedWriter) Write(data []byte) (int, error) {
	n, err := p.w.Write(data)
	p.n += int64(n)
	if err != nil {
		p.ioErr = err
	}
	return n, err
}

// writeAtomic writes beside target and renames the result over target.
func writeAtomic(path, target string, mode os.FileMode, write func(io.Writer) error) error {
	s, err := stage(path, target, mode, write)
	if err != nil {
		return err
	}
	return s.Commit()
}

// Staged is a file written beside its destination but not yet renamed over
// it, so a set of files can be committed together or discarded.
type Staged struct {
	path, target, name string
}

// Stage writes data to a temporary file beside path, ready to Commit; path
// must be absent or a regular file, as there is nothing else to rename over.
func Stage(path string, data []byte) (*Staged, error) {
	target, info, err := Destination(path)
	switch {
	case err != nil:
		return nil, err
	case info == nil:
		return stage(path, target, newFileMode, bytesWriter(data))
	case info.IsDir():
		return nil, fmt.Errorf("cannot write %s: it is a directory", path)
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("cannot write %s: it is not a regular file", path)
	}
	return stage(path, target, info.Mode().Perm(), bytesWriter(data))
}

// StageMode is Stage for a path that is absent, written with mode: the permissions of the file it stood for.
func StageMode(path string, data []byte, mode os.FileMode) (*Staged, error) {
	target, info, err := Destination(path)
	if err != nil || info != nil {
		return Stage(path, data)
	}
	return stage(path, target, mode, bytesWriter(data))
}

// stage writes what write produces, flushed and with mode, to a temporary file beside target.
func stage(path, target string, mode os.FileMode, write func(io.Writer) error) (s *Staged, err error) {
	dir := filepath.Dir(target)
	info, serr := os.Stat(dir)
	switch {
	case os.IsNotExist(serr):
		return nil, fmt.Errorf("cannot write %s: directory %s does not exist", path, dir)
	case serr != nil:
		return nil, serr
	case !info.IsDir():
		return nil, fmt.Errorf("cannot write %s: %s is not a directory", path, dir)
	}
	tmp, err := os.CreateTemp(dir, "."+TempStem(filepath.Base(target))+".*")
	if err != nil {
		return nil, writeError(path, err)
	}
	name := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(name)
			err = writeError(path, err)
		}
	}()
	buffered := bufio.NewWriterSize(tmp, writeBufferBytes)
	if err = write(buffered); err == nil {
		err = buffered.Flush()
	}
	if err != nil {
		_ = tmp.Close()
		return nil, err
	}
	// Without this the rename can reach the disk before the bytes do, which
	// after a crash leaves an empty file where the previous model was.
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err = tmp.Close(); err != nil {
		return nil, err
	}
	// CreateTemp makes the file 0600, which is not what a saved document is.
	// #nosec G302 -- deliberate: see newFileMode.
	if err = os.Chmod(name, mode); err != nil {
		return nil, err
	}
	return &Staged{path: path, target: target, name: name}, nil
}

// Commit renames the staged file over its destination.
func (s *Staged) Commit() error {
	if err := os.Rename(s.name, s.target); err != nil {
		_ = os.Remove(s.name)
		return writeError(s.path, err)
	}
	syncDir(filepath.Dir(s.target))
	return nil
}

// Discard removes the staged file, leaving its destination as it was.
func (s *Staged) Discard() {
	_ = os.Remove(s.name)
}

// TempStem is base cut to fit a temporary file's name beside it, with a dot, a
// separator and up to twelve random bytes added, without splitting a UTF-8 sequence.
func TempStem(base string) string {
	n := maxTempStemBytes
	if len(base) <= n {
		return base
	}
	for n > 0 && !utf8.RuneStart(base[n]) {
		n--
	}
	return base[:n]
}

// writeHeld produces the whole output before writing it through, so output that
// fails to produce leaves a target written in place untouched.
func writeHeld(path, target string, flags int, out *producedWriter) error {
	var held bytes.Buffer
	if err := out.run(&held); err != nil {
		return err
	}
	return writeThrough(path, target, flags, held.Bytes())
}

// writeThrough writes data into target as it stands, without replacing it. A
// pipe or device takes no O_TRUNC, so the caller passes the flags.
func writeThrough(path, target string, flags int, data []byte) error {
	// #nosec G304 -- target is the destination the caller asked to write.
	f, err := os.OpenFile(target, os.O_WRONLY|flags, 0)
	if err != nil {
		return writeError(path, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return writeError(path, err)
	}
	if err := f.Close(); err != nil {
		return writeError(path, err)
	}
	return nil
}

// syncDir flushes the directory entry the rename created. Best-effort: the
// model is already written, so a filesystem that refuses is not a failed save.
func syncDir(dir string) {
	// #nosec G304 -- dir is the directory of the path the caller asked to write.
	f, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = f.Sync()
	_ = f.Close()
}

// Destination returns the file a save should write and what is there now, which
// is nil when nothing is. A symlink resolves to what it points at, so saving
// over a linked model updates the model instead of unlinking it; a link that
// resolves to nothing is written where it points.
func Destination(path string) (target string, info os.FileInfo, err error) {
	info, err = os.Stat(path)
	switch {
	case os.IsNotExist(err):
		// A dangling symlink is written where it points, so the link survives.
		return resolveRegular(path), nil, nil
	case err != nil:
		return "", nil, err
	case !info.Mode().IsRegular():
		// A pipe or device is opened as named: resolving it would land on
		// something like /proc/self/fd's pipe:[…], which cannot be opened.
		return path, info, nil
	}
	return resolveRegular(path), info, nil
}

// resolveRegular returns what path points at when it is a symlink, and path
// itself otherwise.
func resolveRegular(path string) string {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return path
	}
	return readLink(path)
}

// readLink follows a chain of symlinks as far as it resolves, so that a link to
// a link to a model still writes the model.
func readLink(path string) string {
	for range 64 {
		next, err := os.Readlink(path)
		if err != nil {
			return path
		}
		if !filepath.IsAbs(next) {
			next = filepath.Join(filepath.Dir(path), next)
		}
		path = next
	}
	return path
}

// writeError reports a failure against the path the caller named, dropping the
// *os.PathError whose path may be the temporary file it never asked for.
func writeError(path string, err error) error {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return fmt.Errorf("cannot write %s: %w", path, err)
}
