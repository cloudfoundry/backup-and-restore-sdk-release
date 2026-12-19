package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// blockingChild records its env and args, then waits until the test creates
// "release", so the test can inspect the secret file while the child runs.
func blockingChild(outDir string) string {
	script := filepath.Join(outDir, "child.sh")
	Expect(os.WriteFile(script, []byte(fmt.Sprintf(`#!/bin/sh
/usr/bin/env > %[1]s/env
for arg in "$@"; do echo "$arg"; done > %[1]s/args
/usr/bin/touch %[1]s/ready
while [ ! -f %[1]s/release ]; do /bin/sleep 0.05; done
`, outDir)), 0700)).To(Succeed())
	return script
}

func readLines(path string) []string {
	contents, err := os.ReadFile(path)
	Expect(err).NotTo(HaveOccurred())
	return strings.Split(strings.TrimSpace(string(contents)), "\n")
}

var _ = Describe("Command with a secret file", func() {
	var (
		secretsDir string
		outDir     string
	)

	BeforeEach(func() {
		secretsDir = GinkgoT().TempDir()
		outDir = GinkgoT().TempDir()
		os.Setenv(SecretsDirEnv, secretsDir)
		DeferCleanup(os.Unsetenv, SecretsDirEnv)
	})

	runInBackground := func(cmd Command) chan error {
		done := make(chan error, 1)
		go func() {
			_, _, err := cmd.Run()
			done <- err
		}()
		Eventually(filepath.Join(outDir, "ready"), 5*time.Second).Should(BeAnExistingFile())
		return done
	}

	release := func(done chan error) {
		Expect(os.WriteFile(filepath.Join(outDir, "release"), nil, 0600)).To(Succeed())
		Eventually(done, 5*time.Second).Should(Receive(BeNil()))
	}

	expectPrivateFile := func(path, contents string) {
		Expect(filepath.Dir(filepath.Dir(path))).To(Equal(secretsDir))

		dirInfo, err := os.Stat(filepath.Dir(path))
		Expect(err).NotTo(HaveOccurred())
		Expect(dirInfo.Mode().Perm()).To(Equal(os.FileMode(0700)))

		fileInfo, err := os.Stat(path)
		Expect(err).NotTo(HaveOccurred())
		Expect(fileInfo.Mode().Perm()).To(Equal(os.FileMode(0600)))

		Expect(os.ReadFile(path)).To(Equal([]byte(contents)))
	}

	It("puts the file path in the env while the child runs, then removes the directory", func() {
		done := runInBackground(NewCommand(blockingChild(outDir)).
			WithParams("--one").
			WithEnv(map[string]string{"OTHER": "value"}).
			WithSecretFileInEnv("PASSFILE", "pass", "s3cret\n"))

		env := readLines(filepath.Join(outDir, "env"))
		Expect(env).To(ContainElement("OTHER=value"))
		Expect(strings.Join(env, "\n")).NotTo(ContainSubstring("s3cret"))
		var path string
		for _, line := range env {
			if strings.HasPrefix(line, "PASSFILE=") {
				path = strings.TrimPrefix(line, "PASSFILE=")
			}
		}
		Expect(readLines(filepath.Join(outDir, "args"))).To(Equal([]string{"--one"}))
		expectPrivateFile(path, "s3cret\n")

		release(done)
		Expect(filepath.Dir(path)).NotTo(BeAnExistingFile())
		Expect(os.ReadDir(secretsDir)).To(BeEmpty())
	})

	It("passes the file as the first parameter, then removes the directory", func() {
		done := runInBackground(NewCommand(blockingChild(outDir)).
			WithParams("--one", "--two").
			WithSecretFileAsFirstParam("--defaults-extra-file=", "my.cnf", "[client]\n"))

		args := readLines(filepath.Join(outDir, "args"))
		Expect(args).To(HaveLen(3))
		Expect(args[0]).To(HavePrefix("--defaults-extra-file="))
		Expect(args[1:]).To(Equal([]string{"--one", "--two"}))
		path := strings.TrimPrefix(args[0], "--defaults-extra-file=")
		expectPrivateFile(path, "[client]\n")

		release(done)
		Expect(filepath.Dir(path)).NotTo(BeAnExistingFile())
	})

	It("puts several secret files in one private directory, each param where it was added", func() {
		done := runInBackground(NewCommand(blockingChild(outDir)).
			WithParams("--user=admin").
			WithSecretFileAsParam("--ssl-ca=", "ca.pem", "CA").
			WithSecretFileInEnv("KEYFILE", "client.key", "KEY").
			WithParams("--verbose").
			WithSecretFileAsFirstParam("--defaults-extra-file=", "my.cnf", "[client]\n"))

		args := readLines(filepath.Join(outDir, "args"))
		Expect(args).To(HaveLen(4))
		Expect(args[0]).To(HavePrefix("--defaults-extra-file="))
		Expect(args[1]).To(Equal("--user=admin"))
		Expect(args[2]).To(HavePrefix("--ssl-ca="))
		Expect(args[3]).To(Equal("--verbose"))

		var keyPath string
		for _, line := range readLines(filepath.Join(outDir, "env")) {
			if strings.HasPrefix(line, "KEYFILE=") {
				keyPath = strings.TrimPrefix(line, "KEYFILE=")
			}
		}
		defaultsPath := strings.TrimPrefix(args[0], "--defaults-extra-file=")
		caPath := strings.TrimPrefix(args[2], "--ssl-ca=")

		expectPrivateFile(defaultsPath, "[client]\n")
		expectPrivateFile(caPath, "CA")
		expectPrivateFile(keyPath, "KEY")
		Expect(filepath.Dir(caPath)).To(Equal(filepath.Dir(defaultsPath)))
		Expect(filepath.Dir(keyPath)).To(Equal(filepath.Dir(defaultsPath)))

		release(done)
		Expect(os.ReadDir(secretsDir)).To(BeEmpty())
	})

	It("removes the directory when the child fails", func() {
		_, _, err := NewCommand("/bin/sh").
			WithParams("-c", "exit 3").
			WithSecretFileInEnv("PASSFILE", "pass", "s3cret").Run()

		Expect(err).To(HaveOccurred())
		Expect(os.ReadDir(secretsDir)).To(BeEmpty())
	})

	It("does not run the child when no secrets directory can be used", func() {
		os.Setenv(SecretsDirEnv, filepath.Join(secretsDir, "missing"))

		_, _, err := NewCommand(blockingChild(outDir)).
			WithSecretFileInEnv("PASSFILE", "pass", "s3cret").Run()

		Expect(err).To(MatchError(ContainSubstring("no tmpfs directory for secret files")))
		Expect(filepath.Join(outDir, "env")).NotTo(BeAnExistingFile())
	})

	Describe("default directories", func() {
		BeforeEach(func() {
			os.Unsetenv(SecretsDirEnv)
		})

		It("uses only tmpfs directories, the Agent run dir first", func() {
			Expect(secretsDirCandidates()).To(Equal([]string{"/var/vcap/sys/run", "/dev/shm"}))
		})

		It("falls back to the next directory when the first is missing", func() {
			original := defaultSecretsDirs
			DeferCleanup(func() { defaultSecretsDirs = original })
			defaultSecretsDirs = []string{filepath.Join(secretsDir, "missing"), secretsDir}

			dir, err := makePrivateDir()
			Expect(err).NotTo(HaveOccurred())
			Expect(filepath.Dir(dir)).To(Equal(secretsDir))
		})
	})
})
