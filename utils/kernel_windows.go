package utils

// testOpenat2 always passes on Windows: file access is confined through os.Root there, see files/filesystem_windows.go
func testOpenat2() bool {
	return true
}
