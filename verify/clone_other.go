//go:build !darwin

package verify

func cloneFolder(from, to string) bool { return false }
