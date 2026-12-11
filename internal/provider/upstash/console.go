package upstash

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

const (
	// defaultSessionStartTimeout bounds the wait for "started"; a paused Box can
	// need a moment to wake.
	defaultSessionStartTimeout = 2 * time.Minute
	// defaultPingInterval keeps an idle session alive behind a proxy.
	defaultPingInterval = 30 * time.Second
	pingWriteTimeout    = 10 * time.Second
	terminateTimeout    = 2 * time.Second
	stdinChunk          = 4096
	termType            = "TERM=xterm-256color"
	shellBash           = "bash"
	// shellScript starts bash, or sh when bash is missing. It is fixed text
	// without user input. -i keeps the user's ~/.bashrc and the image PATH.
	shellScript = "if command -v bash >/dev/null 2>&1; then exec bash -i; fi; exec sh -i"
)

// consoleArgv maps the requested command to the argv of the session. A plain
// "bash" means an interactive shell that falls back to sh; anything else runs
// as given, with no shell in between.
func consoleArgv(command []string) []string {
	if len(command) == 1 && command[0] == shellBash {
		return []string{"sh", "-c", shellScript}
	}
	return command
}

func (p *Provider) sessionTimeouts() (start, ping time.Duration) {
	start, ping = p.sessionStartTimeout, p.pingInterval
	if start <= 0 {
		start = defaultSessionStartTimeout
	}
	if ping <= 0 {
		ping = defaultPingInterval
	}
	return start, ping
}

// console runs an interactive shell over the exec-session WebSocket until the
// process exits, the connection closes, or ctx ends. A non-zero exit is
// returned as *sandbox.ExitError.
func (p *Provider) console(ctx context.Context, id sandbox.ID, opts sandbox.ExecOptions, dir string) error {
	api, secrets, err := p.clients()
	if err != nil {
		return err
	}
	b, err := findByName(ctx, api, string(id))
	if err != nil {
		return userErr(err, string(id), secrets...)
	}
	conn, err := api.OpenSession(ctx, b.ID)
	if err != nil {
		if ctx.Err() != nil {
			return userErr(ctx.Err(), string(id), secrets...)
		}
		return userErr(err, string(id), secrets...)
	}
	startWait, pingEvery := p.sessionTimeouts()
	s := &consoleSession{
		conn: conn, w: &frameWriter{conn: conn}, opts: opts, name: string(id), secrets: secrets,
		pingEvery: pingEvery,
	}
	return s.run(ctx, startWait, dir)
}

type consoleSession struct {
	conn      *websocket.Conn
	w         *frameWriter
	opts      sandbox.ExecOptions
	name      string
	secrets   []string
	pingEvery time.Duration
	wg        sync.WaitGroup
}

func (s *consoleSession) fail(err error) error { return userErr(err, s.name, s.secrets...) }

// failText is a user error whose message may carry server text, so it is
// redacted before it becomes a message.
func (s *consoleSession) failText(prefix, text, hint string) error {
	msg := redact(errors.New(text), s.secrets...).Error()
	return usererr.New(prefix+msg, hint)
}

func (s *consoleSession) run(parent context.Context, startWait time.Duration, dir string) error {
	ctx, cancel := context.WithCancel(parent)
	defer func() {
		cancel()
		s.wg.Wait() // resize, ping, and the closer end here; the stdin pump may not
	}()
	defer func() { _ = s.conn.Close() }()

	s.wg.Go(func() { s.closeOnDone(ctx, parent) })

	if err := s.w.json(s.startFrame(dir)); err != nil {
		return s.endErr(parent, err)
	}
	_ = s.conn.SetReadDeadline(time.Now().Add(startWait))
	started := false
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			return s.readErr(parent, err, started)
		}
		var f serverFrame
		if json.Unmarshal(data, &f) != nil {
			continue
		}
		done, err := s.handle(ctx, f, &started)
		if done {
			return err
		}
	}
}

// handle reacts to one server frame. done reports that the session ended, and
// err is its result.
func (s *consoleSession) handle(ctx context.Context, f serverFrame, started *bool) (done bool, err error) {
	switch f.Type {
	case frameStarted:
		if *started {
			return false, nil
		}
		if f.Pid <= 0 {
			return true, usererr.New("upstash console failed to start: invalid process id",
				"try again; if it keeps failing, check the Box in the Upstash console")
		}
		*started = true
		_ = s.conn.SetReadDeadline(time.Time{})
		s.launch(ctx)
	case frameStdout:
		s.write(s.opts.Stdout, f.Data)
	case frameStderr:
		out := s.opts.Stderr
		if out == nil {
			out = s.opts.Stdout
		}
		s.write(out, f.Data)
	case frameExit:
		if code := f.exitCode(); code != 0 {
			return true, &sandbox.ExitError{Code: code}
		}
		return true, nil
	case frameError:
		return true, s.serverErr(f.Message, *started)
	}
	return false, nil
}

func (s *consoleSession) serverErr(msg string, started bool) error {
	if msg == "" {
		msg = "the session reported an error"
	}
	if started {
		return s.failText("upstash console ended: ", msg, "open the console again")
	}
	return s.failText("upstash console failed to start: ", msg, "try again in a moment")
}

// readErr turns a failed read into the error the user sees.
func (s *consoleSession) readErr(parent context.Context, err error, started bool) error {
	if parent.Err() != nil {
		return s.fail(parent.Err())
	}
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() && !started {
		return usererr.New("upstash console did not start in time", "the Box may still be waking; try again")
	}
	if started {
		return usererr.Wrap(redact(err, s.secrets...), "upstash console connection closed",
			"open the console again")
	}
	return usererr.Wrap(redact(err, s.secrets...), "upstash console closed before it started",
		"try again in a moment")
}

func (s *consoleSession) endErr(parent context.Context, err error) error {
	if parent.Err() != nil {
		return s.fail(parent.Err())
	}
	return s.fail(err)
}

func (s *consoleSession) startFrame(dir string) startFrame {
	return startFrame{
		Type: frameStart, Argv: consoleArgv(s.opts.Command), TTY: true, Cwd: dir,
		Rows: int(s.opts.Size.Rows), Cols: int(s.opts.Size.Cols), Env: []string{termType},
	}
}

// launch starts the pumps once the process runs. The stdin pump is not
// awaited: a Read on os.Stdin blocks and would hold Exec after the exit.
func (s *consoleSession) launch(ctx context.Context) {
	go s.pumpStdin(ctx)
	s.wg.Go(func() { s.pumpResize(ctx) })
	s.wg.Go(func() { s.keepAlive(ctx) })
}

// closeOnDone unblocks the read loop when the session ends. When the caller
// cancelled, it asks the server to stop the process first, best effort.
func (s *consoleSession) closeOnDone(ctx, parent context.Context) {
	<-ctx.Done()
	if parent.Err() != nil {
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.w.mu.Lock()
			defer s.w.mu.Unlock()
			_ = s.conn.SetWriteDeadline(time.Now().Add(terminateTimeout))
			_ = s.conn.WriteJSON(terminateFrame{Type: frameTerminate})
		}()
		select {
		case <-done:
		case <-time.After(terminateTimeout):
		}
		_ = s.conn.Close()
		<-done // the close fails a stuck write
		return
	}
	_ = s.conn.Close()
}

func (s *consoleSession) pumpStdin(ctx context.Context) {
	r := s.opts.Stdin
	if r == nil {
		return
	}
	buf := make([]byte, stdinChunk)
	for ctx.Err() == nil {
		n, err := r.Read(buf)
		if n > 0 {
			frame := stdinFrame{Type: frameStdin, Data: base64.StdEncoding.EncodeToString(buf[:n])}
			if werr := s.w.json(frame); werr != nil {
				return
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				_ = s.w.json(stdinFrame{Type: frameStdinEnd})
			}
			return
		}
	}
}

func (s *consoleSession) pumpResize(ctx context.Context) {
	ch := s.opts.Resize
	if ch == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case size, ok := <-ch:
			if !ok {
				return
			}
			if size.Rows == 0 || size.Cols == 0 {
				continue
			}
			frame := resizeFrame{Type: frameResize, Rows: int(size.Rows), Cols: int(size.Cols)}
			if err := s.w.json(frame); err != nil {
				return
			}
		}
	}
}

// keepAlive sends WebSocket pings so an idle session survives a proxy. A
// failed ping ends only this goroutine; the read loop sees a dead socket.
func (s *consoleSession) keepAlive(ctx context.Context) {
	ticker := time.NewTicker(s.pingEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(pingWriteTimeout)); err != nil {
				return
			}
		}
	}
}

// write decodes a base64 output frame into w. A bad payload, a nil writer, or
// a closed terminal is not worth stopping the session for.
func (s *consoleSession) write(w io.Writer, data string) {
	if w == nil {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return
	}
	_, _ = w.Write(raw)
}
