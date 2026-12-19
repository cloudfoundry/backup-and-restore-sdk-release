package runner

import (
	"fmt"
	"os"
	"path/filepath"
)

// SecretsDirEnv overrides the directory for secret files, for tests and for VMs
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
	// paramIndex is the position of flag+path among the params; -1 puts it first.
	paramIndex int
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
	return "", fmt.Errorf("no tmpfs directory for secret files: %v", errs)
}

// writeSecretFiles returns one path per secret and the private directory, which the
// caller must remove.
func writeSecretFiles(secrets []secretFile) ([]string, string, error) {
	dir, err := makePrivateDir()
	if err != nil {
		return nil, "", err
	}

	var paths []string
	for _, secret := range secrets {
		path := filepath.Join(dir, secret.name)
		if err := writePrivateFile(path, secret.contents); err != nil {
			os.RemoveAll(dir)
			return nil, "", err
		}
		paths = append(paths, path)
	}

	return paths, dir, nil
}

func writePrivateFile(path, contents string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = file.WriteString(contents)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}
