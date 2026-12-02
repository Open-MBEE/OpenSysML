//go:build js || wasip1

package export

// A WebAssembly build carries no index, keeping the converter it links inside the size its page
// downloads: it resolves no id only a library document's own form writes.
var bundledLibraryElementIndex []byte
