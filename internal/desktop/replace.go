package desktop

import (
	"fmt"
	"os"
	"path/filepath"
)

// ReplaceExe moves tmp over dest. Windows refuses to overwrite an .exe that
// is running (another terminal may be running `laman share` or `laman npm
// run dev` from it), but it does allow renaming one. So when the plain
// rename fails, the old copy is moved aside to dest.old (or dest.old2, …
// when an earlier one is still running too) and tmp takes its place. The
// moved copy keeps running; RemoveOldExes deletes it once it has exited.
func ReplaceExe(tmp, dest string) error {
	err := os.Rename(tmp, dest)
	if err == nil {
		return nil
	}
	if _, statErr := os.Stat(dest); statErr != nil {
		return err // nothing to move aside: the rename failed for another reason
	}
	aside, asideErr := freeAside(dest)
	if asideErr != nil {
		return fmt.Errorf("%w (and %v)", err, asideErr)
	}
	if err := os.Rename(dest, aside); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Rename(aside, dest) // put the working copy back
		return err
	}
	return nil
}

// freeAside returns the first of dest.old, dest.old2, … that does not exist
// or could be removed.
func freeAside(dest string) (string, error) {
	for i := 1; i <= 20; i++ {
		name := dest + ".old"
		if i > 1 {
			name += fmt.Sprint(i)
		}
		if err := os.Remove(name); err == nil || os.IsNotExist(err) {
			return name, nil
		}
	}
	return "", fmt.Errorf("no free name to move %s aside", filepath.Base(dest))
}

// RemoveOldExes deletes the copies ReplaceExe (or `laman update`) moved
// aside from dest. Ones still running stay until the next call.
func RemoveOldExes(dest string) {
	old, _ := filepath.Glob(dest + ".old*")
	for _, f := range old {
		os.Remove(f)
	}
}
