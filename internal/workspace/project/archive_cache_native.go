//go:build !wasm

package project

// maxCachedArchiveBytes bounds the member bytes the cache holds across archives;
// the archive just read is kept whatever its size.
const maxCachedArchiveBytes = 1 << 30
