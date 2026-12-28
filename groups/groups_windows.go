package groups

// IsUserIn is always true on Windows, access is controlled by the ACLs of the data folder
func IsUserIn(groups ...string) bool {
	return true
}
