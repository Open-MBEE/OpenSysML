//go:build !unix

package grpc

import (
	"os"
)

const userLibraryReadFlags = os.O_RDONLY
