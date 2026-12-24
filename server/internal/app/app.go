// Package app puts the program together: the API, the public pages, the website and the admin are
// one process.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pwb/internal/accounts"
	"pwb/internal/core"
	"pwb/internal/migrate"
	"pwb/internal/team"
	"pwb/internal/units"
	"pwb/internal/web"
)

// Program is everything wired together.
type Program struct {
	App     *core.App
	Handler http.Handler
}

// New connects to the database and puts the parts together; nothing runs yet.
func New(ctx context.Context, cfg *core.Config) (*Program, error) {
	pool, err := core.Connect(ctx, cfg)
	if err != nil {
		return nil, err
	}
	a := &core.App{Cfg: cfg, DB: pool}
	a.Handle(core.Route{Path: "ping/", Open: true, NoHead: true, Get: func(r *core.Request) error {
		return r.OK(core.Object{{Key: "ping", Value: "pong"}})
	}})
	accounts.Register(a)
	units.Register(a)
	team.Register(a)
	return &Program{App: a, Handler: a.Common(web.New(a))}, nil
}

// Serve runs until it is told to stop, then finishes what it is doing.
func (p *Program) Serve(ctx context.Context) error {
	listener, err := net.Listen("tcp", ":"+p.App.Cfg.Port)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: p.Handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	slog.Info("server started", "port", p.App.Cfg.Port)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	patience, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return server.Shutdown(patience)
}

const help = `pwb <command>
  serve         run the server
  release       before a deploy: bring the database's tables up to date
  healthcheck   exit 0 when the server on this machine answers
`

// Main runs one command and returns the program's exit code.
func Main(args []string) int {
	command := "serve"
	if len(args) > 0 {
		command = args[0]
	}
	switch command {
	case "healthcheck": // for containers: there is no curl in the image
		return healthcheck()
	case "serve", "release":
	default:
		fmt.Print(help)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, command); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

func run(ctx context.Context, command string) error {
	cfg, err := core.LoadConfig()
	if err != nil {
		return err
	}
	p, err := New(ctx, cfg)
	if err != nil {
		return err
	}
	defer p.App.DB.Close()
	if command == "release" {
		return migrate.Up(ctx, p.App.DB)
	}
	return p.Serve(ctx)
}

func healthcheck() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8000"
	}
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://127.0.0.1:" + port + "/api/v1/ping/")
	if err != nil || res.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
