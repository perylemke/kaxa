package upstash

import (
	"encoding/json"
	"errors"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// sessionDialTimeout bounds the WebSocket handshake of an exec session.
	sessionDialTimeout = 30 * time.Second

	frameStart     = "start"
	frameStarted   = "started"
	frameStdin     = "stdin"
	frameStdinEnd  = "stdin_close"
	frameResize    = "resize"
	frameTerminate = "terminate"
	frameStdout    = "stdout"
	frameStderr    = "stderr"
	frameExit      = "exit"
	frameError     = "error"
)

// sessionURL builds the exec-session WebSocket URL. Like NewWithBaseURL, it
// accepts https (wss) and, for tests, http to a loopback host (ws). The key is
// never part of the URL.
func sessionURL(base, boxID string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil {
		return "", errors.New("upstash: invalid base URL")
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		if !isLoopback(u.Hostname()) {
			return "", errors.New("upstash: the API key is only sent to HTTPS URLs or loopback")
		}
		u.Scheme = "ws"
	default:
		return "", errors.New("upstash: invalid base URL scheme")
	}
	u.RawQuery, u.Fragment = "", ""
	u.Path = ""
	u.RawPath = ""
	return u.String() + "/v2/box/" + url.PathEscape(boxID) + "/exec-session", nil
}

// startFrame opens the process. It has no cmd field: kaxa always sends argv.
type startFrame struct {
	Type string   `json:"type"`
	Argv []string `json:"argv"`
	TTY  bool     `json:"tty,omitempty"`
	Cwd  string   `json:"cwd"`
	Rows int      `json:"rows,omitempty"`
	Cols int      `json:"cols,omitempty"`
	Env  []string `json:"env,omitempty"`
}

type stdinFrame struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
}

type resizeFrame struct {
	Type string `json:"type"`
	Rows int    `json:"rows"`
	Cols int    `json:"cols"`
}

type terminateFrame struct {
	Type string `json:"type"`
}

// serverFrame is any frame the server sends; unused fields stay zero.
type serverFrame struct {
	Type    string          `json:"type"`
	Data    string          `json:"data"`
	Message string          `json:"message"`
	Pid     int             `json:"pid"`
	ExecID  string          `json:"execId"`
	Code    json.RawMessage `json:"code"`
}

// exitCode reads the code of an exit frame; a missing or non-numeric code is -1.
func (f serverFrame) exitCode() int {
	var n *float64
	if err := json.Unmarshal(f.Code, &n); err != nil || n == nil || *n != float64(int(*n)) {
		return -1
	}
	return int(*n)
}

// frameWriter serialises writes: gorilla/websocket allows one writer.
type frameWriter struct {
	mu   sync.Mutex
	conn *websocket.Conn
}

func (w *frameWriter) json(v any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.conn.WriteJSON(v)
}
