//go:build wasm

package project

// maxCachedArchiveBytes bounds the member bytes a WebAssembly process caches across archives, below the
// native bound a browser cannot afford; the archive just read is kept whatever its size.
const maxCachedArchiveBytes = 64 << 20
