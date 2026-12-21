package opencode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

type Control func(action, key string) (any, error)

// SocketPath keeps runtime state outside the replaceable plugin directory.
func SocketPath(executable string) string {
	return filepath.Join(filepath.Dir(executable), "..", "..", ".splash-run", "control.sock")
}

type request struct {
	Action string `json:"action"`
	Key    string `json:"key"`
}

type response struct {
	Action string `json:"action"`
	Data   any    `json:"data,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Listen is called only under the owner's single-instance lock. A private
// directory protects the socket even on systems that ignore socket modes.
func Listen(path string, control Control) (func(), error) {
	return ListenWindows(path, control, nil)
}

// ListenWindows restricts ordinary clients to status when attach is set.
// A window's first line registers it before the proxy starts copying stdio.
// A nil release function rejects a window racing with shutdown.
func ListenWindows(path string, control Control, attach func() func()) (func(), error) {
	dir := filepath.Dir(path)
	if err := PrivateDir(dir); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSocket != 0 {
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serve(ctx, conn, control, attach)
		}
	}()
	return func() {
		cancel()
		listener.Close()
	}, nil
}

// PrivateDir checks the runtime directory before either dialing or listening.
func PrivateDir(dir string) error {
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() || fi.Mode().Perm()&0077 != 0 ||
		fi.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("expected a private Splash socket directory")
	}
	return nil
}

// One JSON line per request and reply. Each window holds one connection;
// disabling the integration revokes existing connections as well.
func serve(ctx context.Context, conn net.Conn, control Control, attach func() func()) {
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	in := bufio.NewScanner(conn)
	in.Buffer(make([]byte, 1024), 1024)
	out := json.NewEncoder(conn)
	window := false
	for first := true; ; first = false {
		if !window {
			conn.SetReadDeadline(time.Now().Add(time.Minute))
		}
		if !in.Scan() || ctx.Err() != nil {
			return
		}
		var req request
		if json.Unmarshal(in.Bytes(), &req) != nil {
			return
		}
		if attach != nil && !window {
			if first && req.Action == "attach" {
				release := attach()
				if release == nil {
					return
				}
				defer release()
				window = true
				conn.SetReadDeadline(time.Time{})
				conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if out.Encode(response{Action: "attach"}) != nil {
					return
				}
				continue
			}
			if req.Action != "status" {
				return
			}
		}
		switch req.Action {
		case "list", "status", "start", "stop":
		case "detach":
			// No reply: closing this stream is equivalent to stdin EOF.
			return
		default:
			return
		}
		data, err := control(req.Action, req.Key)
		reply := response{Action: req.Action, Data: data}
		if err != nil {
			reply.Error = err.Error()
		}
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if out.Encode(reply) != nil {
			return
		}
	}
}
