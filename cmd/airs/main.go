package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"airs/internal/cli"
	"airs/internal/client"
	"airs/internal/config"
	"airs/internal/netinfo"
	"airs/internal/paths"
	"airs/internal/server"
)

// AirDrop (AppKit) must run on the main OS thread.
func init() { runtime.LockOSThread() }

func main() {
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "__serve":
			os.Exit(serve(""))
		case "serve":
			os.Exit(serveAsService())
		}
	}
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}

// serveAsService runs the server until it's stopped, in place of an on-demand
// one. Asked to restart, it runs its binary again in the same process, so
// whatever started it (brew services) keeps track of it. The path isn't
// symlink-resolved: brew's leads to the newest installed version.
func serveAsService() int {
	exe, err := os.Executable()
	if err != nil {
		log.Println(err)
		return 1
	}
	return serve(exe)
}

// serve runs the server: on demand, or as a service restarting from serviceExe.
// It logs to stderr, which is the log file when launchd started it.
func serve(serviceExe string) int {
	log.SetFlags(log.LstdFlags)
	restart, err := run(serviceExe)
	if err != nil {
		log.Println(err)
		return 1
	}
	if restart && serviceExe != "" {
		err := syscall.Exec(serviceExe, []string{serviceExe, "serve"}, os.Environ())
		log.Println("restarting:", err)
		return 1
	}
	return 0
}

// run serves until stopped, and reports whether it stopped for a restart.
func run(serviceExe string) (restart bool, err error) {
	dirs, err := paths.Resolve()
	if err != nil {
		return false, err
	}
	cfg, err := config.Load(dirs.ConfigFile())
	if err != nil {
		return false, err
	}
	d, err := server.NewDaemon(dirs, cfg, netinfo.System())
	if err != nil {
		return false, err
	}
	d.ServiceExe = serviceExe
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if serviceExe == "" {
		err = d.Run(ctx)
	} else {
		err = takeOver(ctx, dirs, d)
	}
	return d.Restarting() && ctx.Err() == nil, err // a signal means stop
}

// takeOver runs d in place of any on-demand server. Another airs command can
// start one between the two steps, so it tries again for a while.
func takeOver(ctx context.Context, dirs paths.Dirs, d *server.Daemon) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := client.TakeOver(dirs); err != nil {
			return err
		}
		err := d.Run(ctx)
		if !errors.Is(err, server.ErrRunning) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}
