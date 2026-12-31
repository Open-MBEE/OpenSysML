//go:build review_repro

package translate_repro_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

// patchZipDeclaredSize rewrites the declared uncompressed size of the named
// entry in both its local header and central-directory record, leaving the
// compressed bytes tiny, so the test exercises the reader's bounds without
// allocating the declared size.
func patchZipDeclaredSize(data []byte, target string, size uint32) []byte {
	out := append([]byte(nil), data...)
	for i := 0; i+46 <= len(out); i++ {
		if binary.LittleEndian.Uint32(out[i:]) != 0x02014b50 {
			continue
		}
		nlen := int(binary.LittleEndian.Uint16(out[i+28:]))
		if i+46+nlen > len(out) || string(out[i+46:i+46+nlen]) != target {
			continue
		}
		binary.LittleEndian.PutUint32(out[i+24:], size)
	}
	for i := 0; i+30 <= len(out); i++ {
		if binary.LittleEndian.Uint32(out[i:]) != 0x04034b50 {
			continue
		}
		nlen := int(binary.LittleEndian.Uint16(out[i+26:]))
		if i+30+nlen > len(out) || string(out[i+30:i+30+nlen]) != target {
			continue
		}
		binary.LittleEndian.PutUint32(out[i+22:], size)
	}
	return out
}

func figuresZip(t *testing.T, streamEntries []string, declared uint32) []byte {
	t.Helper()
	data, err := os.ReadFile("../../../tests/migrate/testdata/xmi/figures.xmi")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name string, content []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	write("com.nomagic.ci.metamodel.project", []byte(`<?xml version="1.0"?><project/>`))
	write("com.nomagic.magicdraw.uml_model.model", data)
	empty := []byte(`<mdOwnedViews xmlns:xmi="http://www.omg.org/spec/XMI/20131001"></mdOwnedViews>`)
	for _, name := range streamEntries {
		write(name, empty)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	out := buf.Bytes()
	for _, name := range streamEntries {
		out = patchZipDeclaredSize(out, name, declared)
	}
	return out
}

// An archive's symbol streams are not included in checkModelSize and a stream
// read error is swallowed by readStreams (continue). Two archives therefore
// parse successfully with no error although their stream entries declare more
// than maxEntrySize and together more than maxModelSize.
func TestArchiveStreamBoundsAreNotEnforced(t *testing.T) {
	t.Run("single entry over maxEntrySize is silently skipped", func(t *testing.T) {
		data := figuresZip(t, []string{"BINARY-blank"}, 600<<20) // > maxEntrySize (512 MiB)
		if _, err := sysmlv1.Parse(data); err == nil {
			t.Fatalf("Parse accepted an archive with a %d-byte stream entry and silently dropped it", 600<<20)
		}
	})
	t.Run("cumulative stream entries over maxModelSize are accepted", func(t *testing.T) {
		names := []string{
			"BINARY-blank", "BINARY-modes", "BINARY-partial", "BINARY-poster",
			"BINARY-roster", "BINARY-stale", "BINARY-unlisted",
		}
		// 7 * 300 MiB = 2100 MiB > maxModelSize (2 GiB), each below maxEntrySize.
		data := figuresZip(t, names, 300<<20)
		if _, err := sysmlv1.Parse(data); err == nil {
			t.Fatalf("Parse accepted an archive whose stream entries declare %d bytes together", uint64(len(names))*(300<<20))
		}
	})
}
