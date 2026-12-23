//go:build !windows

package backup

import "os"

// Link atomically claims the final name. Fail closed on filesystems
// without hard links. The caller unlinks its private staging name.
func publishExclusive(part, final string) error {
	return os.Link(part, final)
}
