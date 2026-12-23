package postgres

import (
	"fmt"
	"strings"

	"database-backup-restore/config"
	"database-backup-restore/runner"
)

func NewPostgresCommand(config config.ConnectionConfig, tempFolderManager config.TempFolderManager, cmd string) runner.Command {
	cmdArgs := []string{
		fmt.Sprintf("--username=%s", config.Username),
		fmt.Sprintf("--host=%s", config.Host),
		fmt.Sprintf("--port=%d", config.Port),
	}

	env := map[string]string{}
	command := runner.NewCommand(cmd).WithParams(cmdArgs...)

	if config.Tls != nil {
		command = command.WithSecretFileInEnv("PGSSLROOTCERT", "root.crt", config.Tls.Cert.Ca)

		if config.Tls.SkipHostVerify {
			env["PGSSLMODE"] = "verify-ca"
		} else {
			env["PGSSLMODE"] = "verify-full"
		}

		if config.Tls.Cert.Certificate != "" {
			command = command.WithSecretFileInEnv("PGSSLCERT", "client.crt", config.Tls.Cert.Certificate)
		}

		if config.Tls.Cert.PrivateKey != "" {
			command = command.WithSecretFileInEnv("PGSSLKEY", "client.key", config.Tls.Cert.PrivateKey)
		}
	}

	return withPassFile(command.WithEnv(env), config.Password)
}

func withPassFile(cmd runner.Command, password string) runner.Command {
	return cmd.WithSecretFileInEnv("PGPASSFILE", "pgpass", PassFileContents(password))
}

// PassFileContents matches any host, port, database, and user. libpq cannot read a
// password that holds a newline from a password file.
func PassFileContents(password string) string {
	escaped := strings.NewReplacer(`\`, `\\`, ":", `\:`).Replace(password)
	return "*:*:*:*:" + escaped + "\n"
}
