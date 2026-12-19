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
	cmd    string
	params []string
	env    map[string]string
	stdin  io.Reader
	secret *secretFile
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
// Run and sets envVar to its path.
func (c Command) WithSecretFileInEnv(envVar, name, contents string) Command {
	c.secret = &secretFile{name: name, contents: contents, envVar: envVar}
	return c
}

// WithSecretFileAsFirstParam is like WithSecretFileInEnv, but passes flag+path as
// the first parameter.
func (c Command) WithSecretFileAsFirstParam(flag, name, contents string) Command {
	c.secret = &secretFile{name: name, contents: contents, flag: flag}
	return c
}

func (c Command) Run() ([]byte, []byte, error) {
	outb := new(bytes.Buffer)
	errb := new(bytes.Buffer)

	params := c.params
	env := c.buildEnvStrings()

	if c.secret != nil {
		path, dir, err := c.secret.write()
		if err != nil {
			return nil, nil, err
		}
		defer os.RemoveAll(dir)

		if c.secret.envVar != "" {
			env = append(env, fmt.Sprintf("%s=%s", c.secret.envVar, path))
		}
		if c.secret.flag != "" {
			params = append([]string{c.secret.flag + path}, params...)
		}
	}

	command := exec.Command(c.cmd, params...)

	command.Env = env

	command.Stdout = io.MultiWriter(outb, os.Stdout)
	command.Stderr = io.MultiWriter(errb, os.Stderr)
	command.Stdin = c.stdin

	err := command.Run()

	return outb.Bytes(), errb.Bytes(), err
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
