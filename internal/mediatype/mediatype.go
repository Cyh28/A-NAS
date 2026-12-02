// Package mediatype names the files A-NAS treats as videos, so that the
// media center catalogs and the file manager previews the same ones (#222).
package mediatype

import (
	_ "embed"
	"encoding/json"
	"path"
	"strings"
)

// The scanner, Web uploader and file preview read the same extension list.
//
//go:embed video-extensions.json
var extensionList []byte

var videoExtensions = func() map[string]bool {
	var extensions []string
	if err := json.Unmarshal(extensionList, &extensions); err != nil {
		panic(err)
	}
	known := make(map[string]bool, len(extensions))
	for _, extension := range extensions {
		known[extension] = true
	}
	return known
}()

// IsVideo reports whether name has a video's extension, in any case.
func IsVideo(name string) bool { return videoExtensions[strings.ToLower(path.Ext(name))] }
