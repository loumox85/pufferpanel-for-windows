//go:build !windows

package utils

import "os"

// LinkBinary makes target, a path relative to the folder of link, available as link
func LinkBinary(target, link string) error {
	_ = os.Remove(link)
	return os.Symlink(target, link)
}
