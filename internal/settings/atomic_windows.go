package settings

import (
	"os"
	"path/filepath"
)

// The upstream renameio backend excludes Windows. Write beside the target
// so os.Rename uses MoveFileEx on the same volume, not a copy and delete.
func WriteAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closed := f.Close()
	if err != nil {
		return err
	}
	if closed != nil {
		return closed
	}
	return os.Rename(tmp, path)
}
