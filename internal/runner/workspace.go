package runner

import (
	"errors"
	"os"
	"path/filepath"
)

func makeWorkspace(parent, id string) (string, error) {
	if !resourceID.MatchString(id) {
		return "", errors.New("invalid workspace identity")
	}
	p := filepath.Join(parent, id)
	if err := os.Mkdir(p, 0700); err != nil {
		return "", err
	}
	if os.Getuid() == 0 {
		uid, gid := workspaceUser()
		if err := os.Chown(p, uid, gid); err != nil {
			return "", err
		}
	}
	if err := syncDir(parent); err != nil {
		return "", err
	}
	return p, nil
}
