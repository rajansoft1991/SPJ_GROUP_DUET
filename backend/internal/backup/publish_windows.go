package backup

import "syscall"

// Both names are in the same directory. MoveFileW refuses an existing
// destination. os.Rename would request MOVEFILE_REPLACE_EXISTING.
func publishExclusive(part, final string) error {
	from, err := syscall.UTF16PtrFromString(part)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(final)
	if err != nil {
		return err
	}
	return syscall.MoveFile(from, to)
}
