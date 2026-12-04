package lsp

// CrossDocumentCapability is the experimental capability a client and the server each advertise for
// cross-document diagrams: renderings naming other documents' declarations, layouts pinned with declaredIn.
const CrossDocumentCapability = "openSysmlCrossDocumentLayout"

// WatchesFilesCapability is the experimental capability a client advertises when it watches the model
// files itself and reports their changes unasked, so the server registers no watcher of its own.
const WatchesFilesCapability = "openSysmlWatchesFiles"
