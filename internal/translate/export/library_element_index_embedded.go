//go:build !js && !wasip1

package export

import _ "embed" // the generated index of the bundled library's element ids

//go:embed stdlib.elementids
var bundledLibraryElementIndex []byte
