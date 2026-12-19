package postgres_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"database-backup-restore/config"
	"database-backup-restore/postgres"
	"database-backup-restore/runner"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("password file", func() {
	var (
		secretsDir string
		outDir     string
		fakePsql   string
		connection config.ConnectionConfig
	)

	BeforeEach(func() {
		secretsDir = GinkgoT().TempDir()
		outDir = GinkgoT().TempDir()
		os.Setenv(runner.SecretsDirEnv, secretsDir)
		DeferCleanup(os.Unsetenv, runner.SecretsDirEnv)

		fakePsql = filepath.Join(outDir, "psql")
		Expect(os.WriteFile(fakePsql, []byte(fmt.Sprintf(`#!/bin/sh
/usr/bin/env > %[1]s/env
/bin/cat "$PGPASSFILE" > %[1]s/passfile
for f in "$PGSSLROOTCERT" "$PGSSLCERT" "$PGSSLKEY"; do [ -n "$f" ] && /bin/cat "$f"; done > %[1]s/tls
echo " PostgreSQL 15.6 on x86_64-pc-linux-gnu"
`, outDir)), 0700)).To(Succeed())

		connection = config.ConnectionConfig{
			Username: "admin",
			Password: `pa:ss\word`,
			Host:     "db.internal",
			Port:     5432,
			Database: "bosh",
		}
	})

	expectPassFileUsedAndRemoved := func() {
		env, err := os.ReadFile(filepath.Join(outDir, "env"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(env)).NotTo(ContainSubstring("PGPASSWORD"))
		Expect(string(env)).NotTo(ContainSubstring("pa:ss"))

		var passFilePath string
		for _, line := range strings.Split(string(env), "\n") {
			if strings.HasPrefix(line, "PGPASSFILE=") {
				passFilePath = strings.TrimPrefix(line, "PGPASSFILE=")
			}
		}
		Expect(passFilePath).To(HavePrefix(secretsDir + "/"))

		Expect(os.ReadFile(filepath.Join(outDir, "passfile"))).To(Equal([]byte(`*:*:*:*:pa\:ss\\word` + "\n")))
		Expect(passFilePath).NotTo(BeAnExistingFile())
		Expect(os.ReadDir(secretsDir)).To(BeEmpty())
	}

	It("is used by commands built with NewPostgresCommand", func() {
		tempFolderManager, err := config.NewTempFolderManager()
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(tempFolderManager.Cleanup)

		_, err = postgres.NewServerVersionDetector(fakePsql).GetVersion(connection, tempFolderManager)
		Expect(err).NotTo(HaveOccurred())

		expectPassFileUsedAndRemoved()
	})

	It("is used by the table checker", func() {
		_, err := postgres.NewTableChecker(connection, fakePsql).FindMissingTables([]string{"users"})
		Expect(err).NotTo(HaveOccurred())

		expectPassFileUsedAndRemoved()
	})

	It("writes the TLS files next to the password file and removes them", func() {
		connection.Tls = &config.TlsConfig{
			Cert: config.CertTlsConfig{Ca: "CA\n", Certificate: "CERT\n", PrivateKey: "KEY\n"},
		}

		_, err := postgres.NewTableChecker(connection, fakePsql).FindMissingTables(nil)
		Expect(err).NotTo(HaveOccurred())
		_, err = postgres.NewServerVersionDetector(fakePsql).GetVersion(connection, config.TempFolderManager{})
		Expect(err).NotTo(HaveOccurred())

		env, err := os.ReadFile(filepath.Join(outDir, "env"))
		Expect(err).NotTo(HaveOccurred())
		for _, name := range []string{"PGSSLROOTCERT", "PGSSLCERT", "PGSSLKEY"} {
			Expect(string(env)).To(MatchRegexp(`(?m)^%s=%s/database-backup-restore-\d+/[a-z.]+$`, name, secretsDir))
		}
		Expect(string(env)).To(ContainSubstring("PGSSLMODE=verify-full"))
		Expect(os.ReadFile(filepath.Join(outDir, "tls"))).To(Equal([]byte("CA\nCERT\nKEY\n")))
		Expect(os.ReadDir(secretsDir)).To(BeEmpty())
	})

	DescribeTable("escapes the password",
		func(password, line string) {
			Expect(postgres.PassFileContents(password)).To(Equal(line + "\n"))
		},
		Entry("plain", "secret", "*:*:*:*:secret"),
		Entry("colon", "a:b", `*:*:*:*:a\:b`),
		Entry("backslash", `a\b`, `*:*:*:*:a\\b`),
		Entry("backslash before colon", `a\:b`, `*:*:*:*:a\\\:b`),
		Entry("star and spaces", " * ", "*:*:*:*: * "),
	)
})
