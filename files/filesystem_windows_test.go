package files

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_fileServer_Windows(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "server")
	require.NoError(t, os.Mkdir(root, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(base, "secret.txt"), []byte("secret"), 0644))

	sfp, err := NewFileServer(root, -1, -1)
	require.NoError(t, err)

	require.NoError(t, sfp.MkdirAll("/world/region", 0755))
	require.NoError(t, sfp.MkdirAll("/world/region", 0755))
	require.NoError(t, sfp.MkdirAll("/", 0755))
	f, err := sfp.OpenFile("/world/region/r.0.0.mca", os.O_CREATE|os.O_WRONLY, 0644|os.ModeSticky)
	require.NoError(t, err)
	_, err = f.WriteString("data")
	require.NoError(t, err)
	require.NoError(t, f.Close())

	fi, err := sfp.Stat("world/region/r.0.0.mca")
	require.NoError(t, err)
	assert.Equal(t, int64(4), fi.Size())
	fi, err = sfp.Stat("/")
	require.NoError(t, err)
	assert.True(t, fi.IsDir())

	for _, path := range []string{`../secret.txt`, `/../secret.txt`, `..\secret.txt`, `world/../../secret.txt`, filepath.Join(base, "secret.txt")} {
		_, err = sfp.OpenFile(path, os.O_RDONLY, 0)
		assert.Error(t, err, path)
		assert.Error(t, sfp.Remove(path), path)
	}

	//a junction can be created without any privilege, so it must not open a way out
	require.NoError(t, exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(root, "out"), base).Run())
	_, err = sfp.OpenFile("out/secret.txt", os.O_RDONLY, 0)
	assert.Error(t, err)
	require.NoError(t, sfp.RemoveAll("out"))
	assert.FileExists(t, filepath.Join(base, "secret.txt"))

	require.NoError(t, sfp.Rename("/world", "/world2"))
	entries, err := sfp.ReadDir("")
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "world2", entries[0].Name())

	require.NoError(t, sfp.RemoveAll("/world2"))
	assert.NoDirExists(t, filepath.Join(root, "world2"))

	//the panel deletes the folder of a server while its file server still exists
	require.NoError(t, os.RemoveAll(root))
}
