package mysql_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"database-backup-restore/config"
	"database-backup-restore/mysql"
	"database-backup-restore/runner"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("defaults extra file", func() {
	var (
		secretsDir  string
		outDir      string
		fakeMysql   string
		artifact    string
		connection  config.ConnectionConfig
		sslProvider mysql.SSLOptionsProvider
	)

	BeforeEach(func() {
		secretsDir = GinkgoT().TempDir()
		outDir = GinkgoT().TempDir()
		os.Setenv(runner.SecretsDirEnv, secretsDir)
		DeferCleanup(os.Unsetenv, runner.SecretsDirEnv)

		fakeMysql = filepath.Join(outDir, "mysql")
		Expect(os.WriteFile(fakeMysql, []byte(fmt.Sprintf(`#!/bin/sh
/usr/bin/env > %[1]s/env
for arg in "$@"; do echo "$arg"; done > %[1]s/args
/bin/cat "${1#--defaults-extra-file=}" > %[1]s/defaults
for arg in "$@"; do case "$arg" in --ssl-ca=*|--ssl-cert=*|--ssl-key=*) /bin/cat "${arg#*=}";; esac; done > %[1]s/tls
`, outDir)), 0700)).To(Succeed())

		artifact = filepath.Join(outDir, "artifact.sql")
		Expect(os.WriteFile(artifact, []byte("SELECT 1;"), 0600)).To(Succeed())

		tempFolderManager, err := config.NewTempFolderManager()
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(tempFolderManager.Cleanup)
		sslProvider = mysql.NewDefaultSSLProvider(tempFolderManager)

		connection = config.ConnectionConfig{
			Username: "admin",
			Password: `pa"ss\word#1`,
			Host:     "db.internal",
			Port:     3306,
			Database: "bosh",
		}
	})

	expectDefaultsFileUsedAndRemoved := func() {
		env, err := os.ReadFile(filepath.Join(outDir, "env"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(env)).NotTo(ContainSubstring("MYSQL_PWD"))
		Expect(string(env)).NotTo(ContainSubstring("word#1"))

		args, err := os.ReadFile(filepath.Join(outDir, "args"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(args)).NotTo(ContainSubstring("word#1"))
		firstArg := strings.Split(string(args), "\n")[0]
		Expect(firstArg).To(HavePrefix("--defaults-extra-file=" + secretsDir + "/"))

		Expect(os.ReadFile(filepath.Join(outDir, "defaults"))).To(Equal(
			[]byte("[client]\npassword=\"pa\\\"ss\\\\word#1\"\n")))
		Expect(strings.TrimPrefix(firstArg, "--defaults-extra-file=")).NotTo(BeAnExistingFile())
		Expect(os.ReadDir(secretsDir)).To(BeEmpty())
	}

	It("is the first argument of a backup", func() {
		Expect(mysql.NewBackuper(connection, fakeMysql, sslProvider, mysql.NewEmptyAdditionalOptionsProvider()).
			Action(artifact)).To(Succeed())

		expectDefaultsFileUsedAndRemoved()
	})

	It("is the first argument of a restore", func() {
		Expect(mysql.NewRestorer(connection, fakeMysql, sslProvider).Action(artifact)).To(Succeed())

		expectDefaultsFileUsedAndRemoved()
	})

	DescribeTable("writes the TLS files to the secrets directory and removes them",
		func(newProvider func(config.TempFolderManager) mysql.SSLOptionsProvider, verifyFlag string) {
			connection.Tls = &config.TlsConfig{
				Cert: config.CertTlsConfig{Ca: "CA\n", Certificate: "CERT\n", PrivateKey: "KEY\n"},
			}

			Expect(mysql.NewRestorer(connection, fakeMysql, newProvider(config.TempFolderManager{})).
				Action(artifact)).To(Succeed())

			args, err := os.ReadFile(filepath.Join(outDir, "args"))
			Expect(err).NotTo(HaveOccurred())
			lines := strings.Split(strings.TrimSpace(string(args)), "\n")
			Expect(lines).To(HaveLen(10))
			Expect(lines[0]).To(HavePrefix("--defaults-extra-file=" + secretsDir + "/"))
			Expect(lines[1:4]).To(Equal([]string{"--user=admin", "--host=db.internal", "--port=3306"}))
			Expect(lines[4]).To(HavePrefix("--ssl-ca=" + secretsDir + "/"))
			Expect(lines[5]).To(HavePrefix("--ssl-cert=" + secretsDir + "/"))
			Expect(lines[6]).To(HavePrefix("--ssl-key=" + secretsDir + "/"))
			Expect(lines[7:]).To(Equal([]string{verifyFlag, "-v", "bosh"}))

			Expect(os.ReadFile(filepath.Join(outDir, "tls"))).To(Equal([]byte("CA\nCERT\nKEY\n")))
			Expect(os.ReadDir(secretsDir)).To(BeEmpty())
		},
		Entry("default provider", func(m config.TempFolderManager) mysql.SSLOptionsProvider {
			return mysql.NewDefaultSSLProvider(m)
		}, "--ssl-mode=VERIFY_IDENTITY"),
		Entry("legacy provider", func(m config.TempFolderManager) mysql.SSLOptionsProvider {
			return mysql.NewLegacySSLOptionsProvider(m)
		}, "--ssl-verify-server-cert"),
	)

	DescribeTable("escapes the password",
		func(password, value string) {
			Expect(mysql.DefaultsFileContents(password)).To(Equal("[client]\npassword=\"" + value + "\"\n"))
		},
		Entry("plain", "secret", "secret"),
		Entry("quote", `a"b`, `a\"b`),
		Entry("backslash", `a\b`, `a\\b`),
		Entry("comment and spaces", " a#b ", " a#b "),
		Entry("control characters", "a\nb\rc\td\be", `a\nb\rc\td\be`),
	)
})
