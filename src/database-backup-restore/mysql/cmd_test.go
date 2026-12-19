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
