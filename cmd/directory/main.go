// Command directory answers which driving school an email address
// belongs to, and serves Kerbway's own public pages.
//
// It is in this repository rather than one of its own because everything
// it needs to be deployed — deploy.sh, the Caddyfile, the systemd units —
// already lives here. A customer clone simply never starts this binary:
// there is exactly one directory, run by us, and many booking apps.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/srikrishna180/driving-schools/internal/directory"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	path := env("SCHOOLS_FILE", "/etc/kerbway/schools.json")
	dir, err := directory.Open(path)
	if err != nil {
		// Refusing to start is right: a directory with no schools in it
		// answers "no such school" to every instructor in the country,
		// which looks exactly like the app being broken.
		log.Error("cannot read the school list", "error", err)
		os.Exit(1)
	}

	addr := env("LISTEN", "127.0.0.1:8090")
	srv := &http.Server{
		Addr:              addr,
		Handler:           directory.NewServer(dir, log).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Info("listening", "addr", addr, "schools", dir.Count(), "file", path)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server stopped", "error", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	log.Info("stopped")
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
