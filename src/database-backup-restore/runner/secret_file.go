package runner

import (
	"fmt"
	"os"
	"path/filepath"
)

// SecretsDirEnv overrides the directory for password files, for tests and for VMs
// without the default tmpfs directories.
const SecretsDirEnv = "DATABASE_BACKUP_RESTORE_SECRETS_DIR"

// /var/vcap/sys/run is the BOSH Agent's root-only tmpfs; /dev/shm is tmpfs on every
// stemcell. The ephemeral disk and os.TempDir() are ext4, so they are never used.
var defaultSecretsDirs = []string{"/var/vcap/sys/run", "/dev/shm"}

type secretFile struct {
	name     string
	contents string
	envVar   string
	flag     string
}

func secretsDirCandidates() []string {
	if dir := os.Getenv(SecretsDirEnv); dir != "" {
		return []string{dir}
	}
	return defaultSecretsDirs
}

func makePrivateDir() (string, error) {
	var errs []error
	for _, base := range secretsDirCandidates() {
		dir, err := os.MkdirTemp(base, "database-backup-restore-")
		if err == nil {
			return dir, nil
		}
		errs = append(errs, err)
	}
	return "", fmt.Errorf("no tmpfs directory for the password file: %v", errs)
}

// write returns the file path and the private directory, which the caller must remove.
func (s secretFile) write() (string, string, error) {
	dir, err := makePrivateDir()
	if err != nil {
		return "", "", err
	}

	path := filepath.Join(dir, s.name)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		os.RemoveAll(dir)
		return "", "", err
	}
	_, err = file.WriteString(s.contents)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", "", err
	}

	return path, dir, nil
}
