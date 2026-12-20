package opencode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"time"
)

type Control func(action, key string) (any, error)

type request struct {
	Action string `json:"action"`
	Key    string `json:"key"`
}

type response struct {
	Action string `json:"action"`
	Data   any    `json:"data,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Listen is called only under Syntha's single-instance lock. A private
// directory protects the socket even on systems that ignore socket modes.
func Listen(path string, control Control) (func(), error) {
	dir := filepath.Dir(path)
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() || fi.Mode().Perm()&0077 != 0 {
		return nil, errors.New("expected a private Syntha socket directory")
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
			go serve(ctx, conn, control)
		}
	}()
	return func() {
		cancel()
		listener.Close()
	}, nil
}

// One JSON line per request and reply. Each window holds one connection;
// disabling the integration revokes existing connections as well.
func serve(ctx context.Context, conn net.Conn, control Control) {
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	in := bufio.NewScanner(conn)
	in.Buffer(make([]byte, 1024), 1024)
	out := json.NewEncoder(conn)
	for {
		conn.SetReadDeadline(time.Now().Add(time.Minute))
		if !in.Scan() || ctx.Err() != nil {
			return
		}
		var req request
		if json.Unmarshal(in.Bytes(), &req) != nil {
			return
		}
		switch req.Action {
		case "list", "status", "manage", "start", "stop":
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
