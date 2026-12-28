package files

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_confine(t *testing.T) {
	root := t.TempDir()
	for path, want := range map[string]string{
		"":                     "",
		"/":                    "",
		"world/level.dat":      "world/level.dat",
		"/world/level.dat":     "world/level.dat",
		"..":                   "",
		"../secret.zip":        "secret.zip",
		"/../secret.zip":       "secret.zip",
		"//../secret.zip":      "secret.zip",
		"//../../secret.zip":   "secret.zip",
		"world/../../a.zip":    "a.zip",
		"//server/share/a.zip": "server/share/a.zip",
	} {
		want = filepath.Join(root, want)
		assert.Equal(t, want, confine(root, path), path)
		assert.Equal(t, want, confine(root, filepath.FromSlash(path)), path)
	}
}
