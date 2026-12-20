package libs

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"runtime/debug"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/pack"
)

//go:generate go run -C ../../../tools ./gen/snapshot

// stdlibSnapshot is the frozen index of the bundled library that `make stdlib-snapshot` generates and embeds, plain
// natively and gzipped on WebAssembly; a tree without the gitignored files leaves it nil and loads the library files.
var stdlibSnapshot []byte

// snapshotMagic opens every snapshot, and snapshotFormatVersion changes
// whenever the stream layout does, so a stale blob is refused, not misread.
const (
	snapshotMagic         = "OpenSysML library snapshot\n"
	snapshotFormatVersion = 40
)

// snapshotCRC checksums the index stream, so a damaged byte that still parses
// is refused rather than decoded into a subtly different library.
var snapshotCRC = crc32.MakeTable(crc32.Castagnoli)

// ErrSnapshotStale reports a snapshot built from different library files, or
// in a different format, than the ones in hand.
var ErrSnapshotStale = errors.New("libs: library snapshot does not match the library files")

// ErrNoSnapshot reports a binary built without a generated snapshot, which
// loads the library files instead.
var ErrNoSnapshot = errors.New("libs: no library snapshot embedded")

// BuildSnapshot loads src into a fresh index the way a process without a
// snapshot would, freezes it, and returns the snapshot bytes for it. The
// result is a function of the files alone: the same files give the same bytes.
func BuildSnapshot(src Source) ([]byte, error) {
	loader := NewLoader(src, nil)
	idx, err := frozenNamed(loader, src)
	if err != nil {
		return nil, err
	}

	w := pack.NewWriter()
	if err := idx.WriteSnapshot(w); err != nil {
		return nil, err
	}
	digest, stream := loader.setDigest(), w.Bytes()
	out := []byte(snapshotMagic)
	out = binary.AppendUvarint(out, snapshotFormatVersion)
	out = binary.AppendUvarint(out, uint64(len(digest)))
	out = append(out, digest...)
	out = binary.AppendUvarint(out, uint64(crc32.Checksum(stream, snapshotCRC)))
	return append(out, stream...), nil
}

// frozenNamed loads src into a fresh index, freezes it and records the positional names of its
// unnamed declarations, which a snapshot carries so that no process derives them again.
func frozenNamed(loader *Loader, src Source) (*symbols.Index, error) {
	idx := symbols.NewIndex()
	if err := loader.LoadAll(idx); err != nil {
		return nil, err
	}
	linkLibraryMetadataBodies(idx)
	idx.Freeze()
	positional, err := naming.LibraryPositional(idx, src.Read)
	if err != nil {
		return nil, err
	}
	idx.RecordPositional(positional)
	return idx, nil
}

func linkLibraryMetadataBodies(idx *symbols.Index) {
	linker := resolve.New(idx)
	linker.Unhinted = true
	linker.SetModel(semantics.NewModel(linker))
	for _, name := range idx.Documents() {
		linker.LinkMetadataBodies(name)
	}
}

// DecodeSnapshot rebuilds the frozen index a snapshot holds, provided it was
// built from files with the given set digest (see Loader.setDigest) in the
// current format; otherwise it reports ErrSnapshotStale.
func DecodeSnapshot(data []byte, digest string) (*symbols.Index, error) {
	rest, ok := bytes.CutPrefix(data, []byte(snapshotMagic))
	if !ok {
		return nil, fmt.Errorf("%w: not a library snapshot", pack.ErrCorrupt)
	}
	version, n := binary.Uvarint(rest)
	if n <= 0 {
		return nil, fmt.Errorf("%w: format version", pack.ErrCorrupt)
	}
	rest = rest[n:]
	size, n := binary.Uvarint(rest)
	if n <= 0 {
		return nil, fmt.Errorf("%w: digest", pack.ErrCorrupt)
	}
	rest = rest[n:]
	if size > uint64(len(rest)) {
		return nil, fmt.Errorf("%w: digest", pack.ErrCorrupt)
	}
	have := string(rest[:size])
	rest = rest[size:]
	if version != snapshotFormatVersion || have != digest {
		return nil, ErrSnapshotStale
	}
	sum, n := binary.Uvarint(rest)
	if n <= 0 {
		return nil, fmt.Errorf("%w: checksum", pack.ErrCorrupt)
	}
	rest = rest[n:]
	if uint64(crc32.Checksum(rest, snapshotCRC)) != sum {
		return nil, fmt.Errorf("%w: checksum mismatch", pack.ErrCorrupt)
	}
	r, err := pack.NewReader(rest)
	if err != nil {
		return nil, err
	}
	// The index is tens of MiB that live for the whole process; collecting
	// while it is built would only re-mark it, so GC waits until it is done.
	gcPause.Lock()
	defer gcPause.Unlock()
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	return symbols.ReadSnapshot(r)
}

// gcPause serialises the decodes that pause GC, so that each restores the
// setting it found.
var gcPause sync.Mutex

// SnapshotIndex returns the frozen library index decoded from the embedded
// snapshot, when the snapshot was built from exactly the files DefaultSource
// yields. It fails with ErrNoSnapshot when the build embedded none, and with
// ErrSnapshotStale when the snapshot was built from other files — an edited
// bundled file, a LibraryPathEnvVar override with other content — and the
// caller loads the files instead.
func SnapshotIndex() (*symbols.Index, error) {
	return snapshotIndexOf(DefaultSource())
}

// snapshotIndexOf is SnapshotIndex over the given source.
func snapshotIndexOf(src Source) (*symbols.Index, error) {
	return snapshotIndexFrom(stdlibSnapshot, src)
}

// snapshotIndexFrom decodes data as the snapshot of src's files; nil data is
// a build that embedded none, and a gzip stream is the form a WebAssembly binary embeds.
func snapshotIndexFrom(data []byte, src Source) (*symbols.Index, error) {
	if data == nil {
		return nil, ErrNoSnapshot
	}
	plain, err := plainSnapshot(data)
	if err != nil {
		return nil, err
	}
	return DecodeSnapshot(plain, NewLoader(src, nil).setDigest())
}

// plainSnapshot returns data unchanged unless it is gzip, in which case it
// returns the decompressed stream the embedded snapshot holds.
func plainSnapshot(data []byte) ([]byte, error) {
	if len(data) < 2 || data[0] != 0x1f || data[1] != 0x8b {
		return data, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("libs: decompress the library snapshot: %w", err)
	}
	plain, err := io.ReadAll(zr)
	if closeErr := zr.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, fmt.Errorf("libs: decompress the library snapshot: %w", err)
	}
	return plain, nil
}
