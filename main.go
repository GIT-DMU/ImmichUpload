// ImmichUpload is a small upload page for a single Immich album.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/GIT-DMU/ImmichUpload/src/app"
	"github.com/GIT-DMU/ImmichUpload/src/web"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	var err error
	switch {
	case len(os.Args) < 2:
		err = serve()
	case os.Args[1] == "healthcheck":
		err = healthcheck()
	default:
		err = app.RunCommand(os.Getenv, os.Args[1:], os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func serve() error {
	config, err := app.LoadConfig(os.Getenv, web.Languages())
	if err != nil {
		return err
	}
	server, err := app.New(config, web.Files())
	if err != nil {
		return err
	}
	defer server.Close()

	httpServer := &http.Server{
		Addr:              fmt.Sprintf(":%d", config.Port),
		Handler:           server,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 << 10,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelError),
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go server.CheckConnection()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		<-ctx.Done()
		slog.Info("Stopping")
		timeout, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if httpServer.Shutdown(timeout) != nil {
			httpServer.Close()
		}
	}()

	slog.Info("ImmichUpload is starting", "version", app.Version, "port", config.Port)
	if err := httpServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-finished // running requests get a moment to complete
	return nil
}

// healthcheck lets the container check itself, the image contains no other programs.
func healthcheck() error {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	client := http.Client{Timeout: 4 * time.Second}
	response, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New(response.Status)
	}
	return nil
}
