// Command splash-control shares one local Splash supervisor across Desktop windows.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/kotuke/syntha/internal/core"
	"github.com/kotuke/syntha/internal/engine"
	"github.com/kotuke/syntha/internal/engines/splash"
	"github.com/kotuke/syntha/internal/opencode"
)

func main() {
	if len(os.Args) > 1 {
		install(os.Args[1:])
		return
	}
	signal.Ignore(syscall.SIGPIPE)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	exe, err := os.Executable()
	if err == nil {
		err = run(ctx, opencode.SocketPath(exe), &localSplash{splash.New()})
	}
	if err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// The panel's supervisor checks the upstream release feed periodically.
// Desktop only needs installed models and the local server.
type localSplash struct{ engine.Engine }
type localInstaller struct{ engine.Installer }

func (s *localSplash) Installer() engine.Installer { return localInstaller{s.Engine.Installer()} }
func (localInstaller) Latest(context.Context) (string, error) {
	return "", errors.New("release checks disabled")
}

func run(ctx context.Context, path string, e engine.Engine) error {
	dir := filepath.Dir(path)
	if err := opencode.PrivateDir(dir); err != nil {
		return err
	}
	// Darwin's sockaddr_un holds only 104 bytes. Both bind and connect
	// resolve this short relative name in the private runtime directory.
	if err := os.Chdir(dir); err != nil {
		return err
	}
	path = filepath.Base(path)
	lock, err := os.Open(".")
	if err != nil {
		return err
	}
	defer lock.Close()
	// Keep the lock through supervisor shutdown. A concurrent opener may
	// see a missing socket during startup or lose the race to the last EOF.
	until := time.Now().Add(45 * time.Second)
	for {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return own(ctx, path, e)
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		conn, err := connect(path)
		if err == nil {
			return proxy(ctx, conn)
		}
		if time.Now().After(until) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func supervisor(e engine.Engine, logDir string, port int) *core.Supervisor {
	return core.New(core.Options{
		Engine: e, LogDir: logDir,
		Settings: core.Settings{Config: engine.Config{Access: engine.AccessLocal, Port: port}},
	})
}

func own(ctx context.Context, path string, e engine.Engine) error {
	sup := supervisor(e, filepath.Dir(path), 8000)
	defer sup.Close()
	var windows atomic.Int64
	windows.Store(1) // Keep the listener alive while connecting our own window.
	done := make(chan struct{})
	release := func() {
		if windows.Add(-1) == 0 {
			close(done)
		}
	}
	attach := func() func() {
		for {
			n := windows.Load()
			if n == 0 {
				return nil
			}
			if windows.CompareAndSwap(n, n+1) {
				return release
			}
		}
	}
	stop, err := opencode.ListenWindows(path, openCodeControl(sup, e), attach)
	if err != nil {
		return err
	}
	defer stop()
	conn, err := connect(path)
	release()
	if err == nil {
		err = proxy(ctx, conn)
		// The first window can close while other windows still need us.
		os.Stdout.Close()
	}
	<-done
	return err
}

func connect(path string) (*net.UnixConn, error) {
	c, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	const hello = "{\"action\":\"attach\"}\n"
	var reply [len(hello)]byte
	if _, err = io.WriteString(c, hello); err == nil {
		_, err = io.ReadFull(c, reply[:])
	}
	if err != nil || string(reply[:]) != hello {
		c.Close()
		if err == nil {
			err = errors.New("unexpected Splash handshake")
		}
		return nil, err
	}
	c.SetDeadline(time.Time{})
	return c.(*net.UnixConn), nil
}

func proxy(ctx context.Context, conn *net.UnixConn) error {
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	go func() {
		_, _ = io.Copy(conn, os.Stdin)
		conn.CloseWrite() // Drain pending replies even for piped one-shot requests.
	}()
	_, err := io.Copy(os.Stdout, conn)
	return err
}
