package convert

import (
	"bytes"
	"testing"
)

// An output returns exactly what was written, however the writes fall on its pieces.
func TestOutputCollectsWhatIsWritten(t *testing.T) {
	for _, sizes := range [][]int{
		nil,
		{0},
		{1},
		{outputPiece},
		{outputPiece - 1, 1},
		{outputPiece - 1, 2, outputPiece},
		{3 * outputPiece, 5},
		{5, 3*outputPiece + 1, 0, 7},
	} {
		var out output
		var want []byte
		next := byte(0)
		for _, size := range sizes {
			data := make([]byte, size)
			for i := range data {
				data[i] = next
				next++
			}
			written, err := out.Write(data)
			if written != size || err != nil {
				t.Fatalf("%v: Write(%d bytes) = %d, %v", sizes, size, written, err)
			}
			want = append(want, data...)
		}
		got := out.Bytes()
		if !bytes.Equal(got, want) {
			t.Errorf("%v: Bytes differs from what was written (%d bytes for %d)", sizes, len(got), len(want))
		}
		if cap(got) != len(got) {
			t.Errorf("%v: Bytes holds %d bytes for %d written", sizes, cap(got), len(got))
		}
		if (got == nil) != (len(want) == 0) {
			t.Errorf("%v: Bytes = nil is %t for %d bytes written", sizes, got == nil, len(want))
		}
		if again := out.Bytes(); again != nil {
			t.Errorf("%v: the output still holds %d bytes after Bytes", sizes, len(again))
		}
	}
}
