package upstash

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

// defaultExecDir is where a command starts when the caller names no directory.
const defaultExecDir = "/workspace/home"

// Exec runs a command in a Box and returns when it exits. The command goes to
// the API as argv, never through a shell. A Box that paused wakes on its own,
// so there is no resume step. With TTY set, Exec opens an interactive session
// over the exec-session WebSocket. Without it, the API takes no stdin, no
// terminal, and no per-call environment. A non-zero exit code is returned as *sandbox.ExitError.
func (p *Provider) Exec(ctx context.Context, id sandbox.ID, opts sandbox.ExecOptions) error {
	if len(opts.Command) == 0 {
		return errors.New("upstash exec: empty command")
	}
	dir, err := sandbox.ResolveExecDir(opts.Dir, defaultExecDir)
	if err != nil {
		return err
	}
	if opts.TTY {
		return p.console(ctx, id, opts, dir)
	}
	if hasInput(opts.Stdin) {
		return usererr.New("upstash exec does not read stdin",
			"remove the pipe or file redirect, or add < /dev/null")
	}
	api, secrets, err := p.clients()
	if err != nil {
		return err
	}
	b, err := findByName(ctx, api, string(id))
	if err != nil {
		return userErr(err, string(id), secrets...)
	}
	res, err := api.Exec(ctx, b.ID, opts.Command, dir)
	if err != nil {
		return userErr(err, string(id), secrets...)
	}
	if err := writeOutput(opts.Stdout, res.Output); err != nil {
		return err
	}
	if err := writeOutput(opts.Stderr, res.Error); err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return &sandbox.ExitError{Code: res.ExitCode}
	}
	return nil
}

func writeOutput(w io.Writer, s string) error {
	if w == nil || s == "" {
		return nil
	}
	_, err := io.WriteString(w, s)
	return err
}

// hasInput reports whether r carries data kaxa would have to send. A nil
// reader and a character device (a terminal or /dev/null) carry none.
func hasInput(r io.Reader) bool {
	if r == nil {
		return false
	}
	f, ok := r.(*os.File)
	if !ok {
		return true
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice == 0
}
