package files

import (
	"errors"
	"os"
	"path/filepath"
)

// ReplaceWithArchive replaces everything in dir by the content of an archive made by Compress.
// The archive is extracted next to dir first, and the current files are only deleted once the new ones are in place,
// so dir is left as it was when anything fails, such as a damaged archive or a file which is in use.
func ReplaceWithArchive(dir, archive string) error {
	parent, name := filepath.Split(filepath.Clean(dir))

	restored, err := os.MkdirTemp(parent, name+".restored-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(restored) }()

	if err = Extract(nil, archive, restored, "*", true, nil); err != nil {
		return err
	}

	previous, err := os.MkdirTemp(parent, name+".previous-")
	if err != nil {
		return err
	}

	if err = moveContents(dir, previous); err != nil {
		//only succeeds when it is empty, so files which could not be moved back are never lost
		_ = os.Remove(previous)
		return err
	}
	if err = moveContents(restored, dir); err != nil {
		err = errors.Join(err, moveContents(previous, dir))
		_ = os.Remove(previous)
		return err
	}

	return os.RemoveAll(previous)
}

// moveContents moves everything in source to target, or nothing when one of the files cannot be moved
func moveContents(source, target string) error {
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}

	for i, entry := range entries {
		err = os.Rename(filepath.Join(source, entry.Name()), filepath.Join(target, entry.Name()))
		if err != nil {
			for _, moved := range entries[:i] {
				err = errors.Join(err, os.Rename(filepath.Join(target, moved.Name()), filepath.Join(source, moved.Name())))
			}
			return err
		}
	}
	return nil
}
