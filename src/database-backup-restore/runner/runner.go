package runner

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

type Command struct {
	cmd     string
	params  []string
	env     map[string]string
	stdin   io.Reader
	secrets []secretFile
}

func NewCommand(cmd string) Command {
	return Command{cmd: cmd}
}

func (c Command) WithParams(params ...string) Command {
	c.params = append(c.params, params...)
	return c
}

func (c Command) WithEnv(env map[string]string) Command {
	c.env = env
	return c
}

func (c Command) WithStdin(stdin io.Reader) Command {
	c.stdin = stdin
	return c
}

// WithSecretFileInEnv writes contents to a 0600 file on tmpfs for the duration of
// Run and sets envVar to its path. All secret files of a command share one 0700 dir.
func (c Command) WithSecretFileInEnv(envVar, name, contents string) Command {
	return c.withSecret(secretFile{name: name, contents: contents, envVar: envVar})
}

// WithSecretFileAsFirstParam is like WithSecretFileInEnv, but passes flag+path as
// the first parameter.
func (c Command) WithSecretFileAsFirstParam(flag, name, contents string) Command {
	return c.withSecret(secretFile{name: name, contents: contents, flag: flag, paramIndex: -1})
}

// WithSecretFileAsParam is like WithSecretFileInEnv, but passes flag+path after the
// params added so far.
func (c Command) WithSecretFileAsParam(flag, name, contents string) Command {
	return c.withSecret(secretFile{name: name, contents: contents, flag: flag, paramIndex: len(c.params)})
}

func (c Command) withSecret(secret secretFile) Command {
	c.secrets = append(append([]secretFile{}, c.secrets...), secret)
	return c
}

func (c Command) Run() ([]byte, []byte, error) {
	outb := new(bytes.Buffer)
	errb := new(bytes.Buffer)

	params := c.params
	env := c.buildEnvStrings()

	if len(c.secrets) > 0 {
		paths, dir, err := writeSecretFiles(c.secrets)
		if err != nil {
			return nil, nil, err
		}
		defer os.RemoveAll(dir)

		var secretEnv []string
		params, secretEnv = c.withSecretPaths(paths)
		env = append(env, secretEnv...)
	}

	command := exec.Command(c.cmd, params...)

	command.Env = env

	command.Stdout = io.MultiWriter(outb, os.Stdout)
	command.Stderr = io.MultiWriter(errb, os.Stderr)
	command.Stdin = c.stdin

	err := command.Run()

	return outb.Bytes(), errb.Bytes(), err
}

func (c Command) withSecretPaths(paths []string) ([]string, []string) {
	var first, env []string
	byIndex := map[int][]string{}
	for i, secret := range c.secrets {
		switch {
		case secret.envVar != "":
			env = append(env, fmt.Sprintf("%s=%s", secret.envVar, paths[i]))
		case secret.paramIndex < 0:
			first = append(first, secret.flag+paths[i])
		default:
			byIndex[secret.paramIndex] = append(byIndex[secret.paramIndex], secret.flag+paths[i])
		}
	}

	params := first
	for i := 0; i <= len(c.params); i++ {
		params = append(params, byIndex[i]...)
		if i < len(c.params) {
			params = append(params, c.params[i])
		}
	}
	return params, env
}

func (c Command) buildEnvStrings() []string {
	var env []string
	for key, value := range c.env {
		env = append(env, fmt.Sprintf("%s=%s", key, value))
	}
	return env
}

func (c Command) String() string {
	env := strings.Join(c.buildEnvStrings(), " ")
	params := strings.Join(c.params, " ")
	return fmt.Sprintf("%s %s %s", env, c.cmd, params)
}
