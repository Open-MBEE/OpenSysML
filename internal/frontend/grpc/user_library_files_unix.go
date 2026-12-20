//go:build unix

package grpc

import (
	"os"
	"syscall"
)

// A regular file can be replaced by a FIFO between the directory scan and open.
const userLibraryReadFlags = os.O_RDONLY | syscall.O_NONBLOCK
