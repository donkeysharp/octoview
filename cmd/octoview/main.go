// Command octoview serves a simple, read-only view of a GitHub organization.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"octoview/internal/api"
	"octoview/internal/catalog"
	"octoview/internal/config"
	"octoview/internal/github"
	"octoview/internal/store"
	"octoview/web"
)

const usage = `Usage: octoview <command>

Commands:
  serve   Start the web server
  sync    Refresh the stored list of repositories

Settings come from environment variables or a .env file. See .env.example.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	var command func(context.Context, *app) error
	switch args[0] {
	case "serve":
		command = serve
	case "sync":
		command = syncCatalog
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "unexpected argument %q\n", flags.Arg(0))
		return 2
	}

	a, err := newApp(stdout, stderr)
	if err == nil {
		defer a.store.Close()
		err = command(ctx, a)
	}
	if err != nil {
		fmt.Fprintf(stderr, "octoview %s: %v\n", args[0], err)
		return 1
	}
	return 0
}

type app struct {
	config config.Config
	github *github.Client
	store  *store.Store
	stdout io.Writer
	log    *slog.Logger
}

func newApp(stdout, stderr io.Writer) (*app, error) {
	c, err := config.Load(".env")
	if err != nil {
		return nil, err
	}
	client, err := github.New(github.Options{Token: c.Token, Org: c.Org, APIURL: c.APIURL})
	if err != nil {
		return nil, err
	}
	s, err := store.Open(c.DB, c.Org)
	if err != nil {
		return nil, err
	}
	return &app{c, client, s, stdout, slog.New(slog.NewTextHandler(stderr, nil))}, nil
}

func syncCatalog(ctx context.Context, a *app) error {
	counts, err := catalog.Sync(ctx, a.github, a.store)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "Synced %s: %d added, %d updated, %d removed\n", a.config.Org, counts.Added, counts.Updated, counts.Removed)
	a.warnIfEmpty(ctx)
	return nil
}

// warnIfEmpty explains the usual causes of a catalog without repositories.
func (a *app) warnIfEmpty(ctx context.Context) {
	if repos, err := a.store.List(ctx); err == nil && len(repos) == 0 {
		a.log.Warn("the token cannot see any repositories: it may be waiting for approval by an organization owner, " +
			"or have access to public repositories only. Once that is fixed, run: octoview sync")
	}
}

func serve(ctx context.Context, a *app) error {
	synced, counts, err := catalog.EnsureSynced(ctx, a.github, a.store)
	if err != nil {
		return fmt.Errorf("first sync of %s failed: %w", a.config.Org, err)
	}
	if synced {
		a.log.Info("first sync done", "org", a.config.Org, "repositories", counts.Added)
	}
	a.warnIfEmpty(ctx)

	listener, err := net.Listen("tcp", a.config.Addr)
	if err != nil {
		return err
	}
	if ip := listener.Addr().(*net.TCPAddr).IP; !ip.IsLoopback() {
		a.log.Warn("listening beyond this machine: there is no login, so anyone who can connect can read the organization's data")
	}
	server := &http.Server{
		Handler: (&api.Server{
			Org: a.config.Org, GitHub: a.github, Store: a.store, Static: web.Dist(), Log: a.log,
		}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	a.log.Info("ready", "org", a.config.Org, "address", "http://"+listener.Addr().String())

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(stop)
	}
}
