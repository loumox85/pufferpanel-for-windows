package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const linkHeader = "@rem pufferpanel-link "

// LinkBinary makes target, a path relative to the folder of link, available as link.
// Windows needs a privilege to create symlinks, so this writes a small script instead.
func LinkBinary(target, link string) error {
	_ = os.Remove(link)
	content := fmt.Sprintf("%s%s\r\n@\"%%~dp0%s\" %%*\r\n", linkHeader, target, target)
	return os.WriteFile(link+".cmd", []byte(content), 0644)
}

// ResolveBinaryLink gives the real program behind a script written by LinkBinary, or path itself for anything else
func ResolveBinaryLink(path string) string {
	if !strings.EqualFold(filepath.Ext(path), ".cmd") {
		return path
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return path
	}
	first, _, _ := strings.Cut(string(data), "\r\n")
	target, ok := strings.CutPrefix(first, linkHeader)
	if !ok {
		return path
	}
	return filepath.Join(filepath.Dir(path), target)
}
