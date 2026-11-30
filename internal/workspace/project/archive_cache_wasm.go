//go:build wasm

package project

// maxCachedArchiveBytes bounds the member bytes a WebAssembly process caches
// across archives: a browser cannot afford the native bound.
const maxCachedArchiveBytes = 64 << 20
