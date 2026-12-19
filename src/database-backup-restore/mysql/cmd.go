package mysql

import (
	"fmt"
	"strings"

	"database-backup-restore/config"
	"database-backup-restore/runner"
)

func NewMysqlCommand(config config.ConnectionConfig, cmd string, sslOptionsProvider SSLOptionsProvider) runner.Command {
	cmdArgs := []string{
		"--user=" + config.Username,
		"--host=" + config.Host,
		fmt.Sprintf("--port=%d", config.Port),
	}

	command := sslOptionsProvider.AddSSLParams(runner.NewCommand(cmd).WithParams(cmdArgs...), config.Tls)

	// mysql and mysqldump accept --defaults-extra-file only as the first argument.
	return command.
		WithEnv(map[string]string{}).
		WithSecretFileAsFirstParam("--defaults-extra-file=", "my.cnf", DefaultsFileContents(config.Password))
}

func DefaultsFileContents(password string) string {
	escaped := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		"\n", `\n`,
		"\r", `\r`,
		"\t", `\t`,
		"\b", `\b`,
	).Replace(password)
	return "[client]\npassword=\"" + escaped + "\"\n"
}
