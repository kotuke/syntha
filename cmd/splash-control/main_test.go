package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kotuke/syntha/internal/engine"
	"github.com/kotuke/syntha/internal/opencode"
)

func TestWindowProcess(t *testing.T) {
	path := os.Getenv("SPLASH_TEST_SOCKET")
	if path == "" {
		return
	}
	e := &controlEngine{
		id: "splash", installed: true,
		models: []engine.Model{{ID: "test", Name: strconv.Itoa(os.Getpid())}},
	}
	if err := run(context.Background(), path, e); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}

func TestSharedOwner(t *testing.T) {
	base := filepath.Join(t.TempDir(), strings.Repeat("x", 110))
	if err := os.Mkdir(base, 0700); err != nil {
		t.Fatal(err)
	}
	path := opencode.SocketPath(filepath.Join(base, "plugins", "splash", "splash-control"))
	if path != filepath.Join(base, ".splash-run", "control.sock") {
		t.Fatal(path)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	type window struct {
		cmd *exec.Cmd
		in  io.WriteCloser
		out *json.Decoder
	}
	open := func() window {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWindowProcess$")
		cmd.Env = append(os.Environ(), "SPLASH_TEST_SOCKET="+path)
		cmd.Stderr = os.Stderr
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cmd.ProcessState == nil {
				_ = cmd.Wait()
			}
		})
		return window{cmd, in, json.NewDecoder(out)}
	}
	owner := func(w window) string {
		if _, err := fmt.Fprintln(w.in, `{"action":"list"}`); err != nil {
			t.Fatal(err)
		}
		var reply struct{ Data []openCodeModel }
		if err := w.out.Decode(&reply); err != nil || len(reply.Data) != 1 {
			t.Fatalf("list: %+v %v", reply, err)
		}
		return reply.Data[0].Name
	}
	first, second := open(), open()
	pid := owner(first)
	if pid != owner(second) {
		t.Fatal("windows elected different owners")
	}
	if pid == strconv.Itoa(second.cmd.Process.Pid) {
		first, second = second, first
	}
	if pid != strconv.Itoa(first.cmd.Process.Pid) {
		t.Fatal("unexpected owner", pid)
	}
	t.Chdir(filepath.Dir(path))
	observer, err := net.Dial("unix", filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	observer.SetDeadline(time.Now().Add(12 * time.Second))
	fmt.Fprintln(observer, `{"action":"status"}`)
	var reply struct{ Action string }
	if err := json.NewDecoder(observer).Decode(&reply); err != nil || reply.Action != "status" {
		t.Fatalf("observer: %+v %v", reply, err)
	}
	fmt.Fprintln(first.in, `{"action":"detach"}`)
	if err := first.out.Decode(&reply); err != io.EOF {
		t.Fatal("owner stdout:", err)
	}
	if pid != owner(second) {
		t.Fatal("owner lost after first EOF")
	}
	second.in.Close()
	for _, w := range []window{second, first} {
		if err := w.cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("status connection kept the socket alive:", err)
	}
}
