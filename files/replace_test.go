package files

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReplaceWithArchive(t *testing.T) {
	write := func(t *testing.T, path, content string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))
	}
	read := func(t *testing.T, path string) string {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(data)
	}
	// a server which changed since its backup
	setup := func(t *testing.T) (dir, archive string) {
		root := t.TempDir()
		dir = filepath.Join(root, "servers", "abcd")
		archive = filepath.Join(root, "backup.tar.gz")
		write(t, filepath.Join(dir, "a.txt"), "backup")
		write(t, filepath.Join(dir, "world", "level.dat"), "backup")
		require.NoError(t, Compress(nil, archive, []string{dir}))
		write(t, filepath.Join(dir, "a.txt"), "current")
		write(t, filepath.Join(dir, "world", "level.dat"), "current")
		write(t, filepath.Join(dir, "world", "new.dat"), "current")
		return
	}
	requireUntouched := func(t *testing.T, dir string) {
		require.Equal(t, "current", read(t, filepath.Join(dir, "a.txt")))
		require.Equal(t, "current", read(t, filepath.Join(dir, "world", "level.dat")))
		require.Equal(t, "current", read(t, filepath.Join(dir, "world", "new.dat")))
	}
	requireNoLeftovers := func(t *testing.T, dir string) {
		entries, err := os.ReadDir(filepath.Dir(dir))
		require.NoError(t, err)
		require.Len(t, entries, 1)
	}

	t.Run("replaces everything", func(t *testing.T) {
		dir, archive := setup(t)
		require.NoError(t, ReplaceWithArchive(dir, archive))
		require.Equal(t, "backup", read(t, filepath.Join(dir, "a.txt")))
		require.Equal(t, "backup", read(t, filepath.Join(dir, "world", "level.dat")))
		require.NoFileExists(t, filepath.Join(dir, "world", "new.dat"))
		requireNoLeftovers(t, dir)
	})

	t.Run("damaged archive", func(t *testing.T) {
		dir, archive := setup(t)
		info, err := os.Stat(archive)
		require.NoError(t, err)
		require.NoError(t, os.Truncate(archive, info.Size()/2))
		require.Error(t, ReplaceWithArchive(dir, archive))
		requireUntouched(t, dir)
		requireNoLeftovers(t, dir)
	})

	t.Run("missing archive", func(t *testing.T) {
		dir, archive := setup(t)
		require.Error(t, ReplaceWithArchive(dir, archive+".missing"))
		requireUntouched(t, dir)
		requireNoLeftovers(t, dir)
	})

	t.Run("file in use", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("only Windows refuses to move a file which is in use")
		}
		dir, archive := setup(t)
		file, err := os.Open(filepath.Join(dir, "world", "level.dat"))
		require.NoError(t, err)
		defer func() { _ = file.Close() }()
		require.Error(t, ReplaceWithArchive(dir, archive))
		requireUntouched(t, dir)
		requireNoLeftovers(t, dir)
	})
}
