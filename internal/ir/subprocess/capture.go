package subprocess

import (
	"bytes"
	"context"
	"sync"
)

// BoundedBuffer keeps the prefix and optionally stops the process on overflow.
type BoundedBuffer struct {
	mu    sync.Mutex
	kept  bytes.Buffer
	limit int
	over  bool
	stop  context.CancelFunc
}

// NewBoundedBuffer is a buffer of limit bytes that calls stop when the limit is passed.
func NewBoundedBuffer(limit int, stop context.CancelFunc) *BoundedBuffer {
	return &BoundedBuffer{limit: max(limit, 0), stop: stop}
}

func (b *BoundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.limit - b.kept.Len(); len(p) > room {
		b.kept.Write(p[:room])
		b.over = true
		if b.stop != nil {
			b.stop()
		}
		return len(p), nil
	}
	return b.kept.Write(p)
}

// Bytes is a copy of what was kept.
func (b *BoundedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Clone(b.kept.Bytes())
}

// Over reports whether the limit was passed.
func (b *BoundedBuffer) Over() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.over
}

// Tail keeps the most recent limit bytes of a diagnostic stream.
type Tail struct {
	limit int
	kept  []byte
	over  bool
}

func NewTail(limit int) *Tail {
	return &Tail{limit: max(limit, 0)}
}

func (b *Tail) Write(p []byte) (int, error) {
	n := len(p)
	if n > b.limit-len(b.kept) {
		b.over = true
		if n >= b.limit {
			b.kept = b.kept[:0]
			p = p[n-b.limit:]
		} else {
			b.kept = b.kept[:copy(b.kept, b.kept[n-(b.limit-len(b.kept)):])]
		}
	}
	b.kept = append(b.kept, p...)
	return n, nil
}

func (b *Tail) String() string { return string(b.kept) }

func (b *Tail) Over() bool { return b.over }
