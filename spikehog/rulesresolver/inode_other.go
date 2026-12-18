//go:build !unix

package rulesresolver

import "os"

// inode is unknown here: spikehog runs on Linux, and other systems fall back to mtime and size.
func inode(os.FileInfo) uint64 { return 0 }
