package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pufferpanel/pufferpanel/v3/utils"
)

var ErrInvalidAccess = errors.New("invalid access")
var ErrSymlinkNotSupported = errors.New("symlinks are not supported")

type FileServer interface {
	fs.FS
	fs.ReadDirFS
	fs.StatFS

	Prefix() string

	Stat(name string) (fs.FileInfo, error)
	Mkdir(path string, mode os.FileMode) error
	MkdirAll(path string, mode os.FileMode) error
	OpenFile(path string, flags int, mode os.FileMode) (*os.File, error)
	Remove(path string) error
	Rename(source, target string) error
	RemoveAll(path string) error
	Glob(pattern string) ([]string, error)
	Symlink(oldname, newname string) error

	Close() error
}

// fileServer confines every access to dir through os.Root, which refuses anything that resolves outside of it,
// including through symlinks and junctions.
// The root is opened for each call, because Windows does not let anyone delete a folder which has an open handle.
type fileServer struct {
	dir string
}

func NewFileServer(prefix string, uid, gid int) (FileServer, error) {
	f := &fileServer{dir: prefix}
	return f, f.with(func(*os.Root) error { return nil })
}

func (sfp *fileServer) with(f func(root *os.Root) error) error {
	root, err := os.OpenRoot(sfp.dir)
	if err != nil {
		return err
	}
	defer utils.Close(root)
	return f(root)
}

func (sfp *fileServer) Prefix() string {
	return sfp.dir
}

func (sfp *fileServer) Close() error {
	return nil
}

func (sfp *fileServer) Open(name string) (fs.File, error) {
	return sfp.OpenFile(name, os.O_RDONLY, 0644)
}

func (sfp *fileServer) OpenFile(path string, flags int, mode os.FileMode) (file *os.File, err error) {
	err = sfp.with(func(root *os.Root) (e error) {
		file, e = root.OpenFile(prepPath(path), flags, mode.Perm())
		return
	})
	return
}

func (sfp *fileServer) Stat(name string) (info fs.FileInfo, err error) {
	err = sfp.with(func(root *os.Root) (e error) {
		info, e = root.Stat(prepPath(name))
		return
	})
	return
}

func (sfp *fileServer) ReadDir(name string) ([]fs.DirEntry, error) {
	folder, err := sfp.OpenFile(name, os.O_RDONLY, 0755)
	if err != nil {
		return nil, err
	}
	defer utils.Close(folder)

	return folder.ReadDir(0)
}

func (sfp *fileServer) Glob(pattern string) ([]string, error) {
	parent := filepath.Base(pattern)
	if parent == pattern {
		parent = "."
	}

	files, err := sfp.ReadDir(parent)
	if err != nil {
		return nil, err
	}

	results := make([]string, 0)
	for _, v := range files {
		if matches, _ := filepath.Match(pattern, v.Name()); matches {
			results = append(results, v.Name())
		}
	}
	return results, nil
}

func (sfp *fileServer) Symlink(string, string) error {
	//creating links needs a special privilege on Windows
	return ErrSymlinkNotSupported
}

func (sfp *fileServer) Mkdir(path string, mode os.FileMode) error {
	return sfp.with(func(root *os.Root) error {
		return root.Mkdir(prepPath(path), mode.Perm())
	})
}

func (sfp *fileServer) MkdirAll(path string, mode os.FileMode) error {
	path = prepPath(path)
	if path == "." {
		return nil
	}
	return sfp.with(func(root *os.Root) error {
		return root.MkdirAll(path, mode.Perm())
	})
}

func (sfp *fileServer) Rename(source, target string) error {
	return sfp.with(func(root *os.Root) error {
		return root.Rename(prepPath(source), prepPath(target))
	})
}

func (sfp *fileServer) Remove(path string) error {
	return sfp.with(func(root *os.Root) error {
		return root.Remove(prepPath(path))
	})
}

func (sfp *fileServer) RemoveAll(path string) error {
	return sfp.with(func(root *os.Root) error {
		return root.RemoveAll(prepPath(path))
	})
}

// prepPath turns a panel path, such as "/world/level.dat", into a path relative to the root
func prepPath(path string) string {
	return filepath.Clean(strings.TrimLeft(filepath.FromSlash(path), `\`))
}
