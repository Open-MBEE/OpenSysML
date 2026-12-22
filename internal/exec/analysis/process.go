package analysis

import (
	"context"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/subprocess"
)

// OutputLimitEnv names the environment variable bounding what one external process may
// write: one reply or one protocol line on standard output, and the whole of standard
// error, for tools and engines alike. Bytes, or bytes with a `K`, `M` or `G` suffix.
const OutputLimitEnv = "OPENSYSML_TOOL_MAX_OUTPUT"

// DefaultOutputLimit is the bound when OutputLimitEnv is unset or unusable.
const DefaultOutputLimit = 64 << 20

// OutputLimitFromEnv reads OutputLimitEnv, falling back to DefaultOutputLimit for an unset,
// unparsable or non-positive value.
func OutputLimitFromEnv() int {
	text := strings.TrimSpace(os.Getenv(OutputLimitEnv))
	if text == "" {
		return DefaultOutputLimit
	}
	n, ok := parseByteSize(text)
	if !ok || n <= 0 {
		return DefaultOutputLimit
	}
	return n
}

// parseByteSize reads a size: a plain byte count, or one with a K, M or G suffix (binary).
// A size that does not fit an int is not a size.
func parseByteSize(text string) (int, bool) {
	shift := 0
	switch {
	case strings.HasSuffix(text, "G"):
		shift, text = 30, strings.TrimSuffix(text, "G")
	case strings.HasSuffix(text, "M"):
		shift, text = 20, strings.TrimSuffix(text, "M")
	case strings.HasSuffix(text, "K"):
		shift, text = 10, strings.TrimSuffix(text, "K")
	}
	n, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil || n < 0 || n > math.MaxInt64>>shift || n<<shift > math.MaxInt {
		return 0, false
	}
	return int(n << shift), true
}

type BoundedBuffer = subprocess.BoundedBuffer

// NewBoundedBuffer is a buffer of limit bytes that calls stop when the limit is passed.
func NewBoundedBuffer(limit int, stop context.CancelFunc) *BoundedBuffer {
	return subprocess.NewBoundedBuffer(limit, stop)
}
