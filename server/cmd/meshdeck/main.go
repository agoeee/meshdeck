// Command meshdeck connects to Meshtastic nodes over TCP and serves a web dashboard for them.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"meshdeck/internal/core"
	"meshdeck/internal/store"
	"meshdeck/internal/web"
)

var version = "dev"

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func main() {
	listen := flag.String("listen", env("MESHDECK_LISTEN", ":8080"), "HTTP listen address")
	dataDir := flag.String("data", env("MESHDECK_DATA", "./data"), "data directory")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if err := run(*listen, *dataDir); err != nil {
		fmt.Fprintln(os.Stderr, "meshdeck:", err)
		os.Exit(1)
	}
}

func run(listen, dataDir string) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	st, err := store.Open(filepath.Join(dataDir, "meshdeck.db"))
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	bus := core.NewBus()
	logs := core.NewLogs(bus, 2000)
	logs.Add("info", "meshdeck", "MeshDeck %s starting, data in %s", version, dataDir)
	m, err := core.NewManager(ctx, st, bus, logs)
	if err != nil {
		return err
	}
	defer m.Close()

	srv := &http.Server{Addr: listen, Handler: web.New(m, version).Handler(), ReadHeaderTimeout: 10 * time.Second,
		// Ends the open event streams on shutdown, which would otherwise hold it up.
		BaseContext: func(net.Listener) context.Context { return ctx }}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	logs.Add("info", "meshdeck", "listening on %s", listen)
	select {
	case <-ctx.Done():
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	return nil
}
