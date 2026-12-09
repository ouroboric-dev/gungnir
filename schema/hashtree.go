package schema

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
)

// HashTree is the SHA-256 of the files of dir in fsys, in the format of odin/internal/realm, so Gungnir and Odin
// hash a folder alike: for each regular file, in the order fs.WalkDir visits (names sorted within each folder, so
// by path segments), "<file|exec>\x00<path>\x00<size>\x00<bytes>", the path relative to dir with slashes, "exec"
// when any execute bit is set. A symbolic link or any file that is not regular is refused, and so is a dir that
// is a link. A folder named .git directly in dir is skipped, as Odin skips it.
func HashTree(fsys fs.FS, dir string) (string, error) {
	if !fs.ValidPath(dir) {
		return "", fmt.Errorf("%q is not a folder path of the library", dir)
	}
	if st, err := fs.Lstat(fsys, dir); err != nil {
		return "", err
	} else if st.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%s is a symlink; a part holds its own files and folders, and a link could lead out of it", dir)
	} else if !st.IsDir() {
		return "", fmt.Errorf("%s is not a folder", dir)
	}
	h := sha256.New()
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir {
			return nil
		}
		rel := p
		if dir != "." {
			rel = p[len(dir)+1:]
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			return fmt.Errorf("%s is a symlink; a part holds its own files and folders, and a link could lead out of it", path.Join(dir, rel))
		case d.IsDir():
			if rel == ".git" {
				return fs.SkipDir
			}
			return nil
		case !d.Type().IsRegular():
			return fmt.Errorf("%s is %s, not a regular file", path.Join(dir, rel), d.Type())
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		mode := "file"
		if info.Mode()&0o111 != 0 {
			mode = "exec"
		}
		fmt.Fprintf(h, "%s\x00%s\x00%d\x00", mode, rel, len(b))
		h.Write(b)
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
