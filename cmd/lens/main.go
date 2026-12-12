// lens — panel API va MCP (serve), migratsiyalar, admin yaratiş, healthcheck.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shranet/lens-backend/internal/agentapi"
	"github.com/shranet/lens-backend/internal/core"
	"github.com/shranet/lens-backend/internal/db"
	"github.com/shranet/lens-backend/internal/web"
	"github.com/shranet/lens-backend/migrations"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "işlatiş: lens serve | migrate | admin create --login L --name N | healthcheck")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(log)
	case "migrate":
		err = runMigrations()
	case "admin":
		err = adminCreate(os.Args[2:])
	case "healthcheck":
		err = healthcheck()
	default:
		err = fmt.Errorf("nomaʼlum buyruq: %s", os.Args[1])
	}
	if err != nil {
		log.Error("lens", "err", err)
		os.Exit(1)
	}
}

func databaseURL() (string, error) {
	u := os.Getenv("DATABASE_URL")
	if u == "" {
		return "", errors.New("DATABASE_URL yóq")
	}
	return u, nil
}

// origins — PUBLIC_URL (MCP ning internetdagi manzili, ixtiyoriy) va PANEL_URL (Tailscale dagi panel; PUBLIC_URL
// bólsa majburiy): https://host yoki http://host[:port], yólsiz.
func origins() (web.Origins, error) {
	o := web.Origins{Public: os.Getenv("PUBLIC_URL"), Panel: os.Getenv("PANEL_URL")}
	if o.Public == "" {
		return o, nil
	}
	for k, v := range map[string]string{"PUBLIC_URL": o.Public, "PANEL_URL": o.Panel} {
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.User != nil {
			return o, fmt.Errorf("%s: https://host yoki http://host:port kerak (yólsiz), bor: %q", k, v)
		}
	}
	if !strings.HasPrefix(o.Public, "https://") {
		return o, errors.New("PUBLIC_URL faqat https:// (Claude connectorlari http ni qabul qilmaydi)")
	}
	return o, nil
}

func runMigrations() error {
	url, err := databaseURL()
	if err != nil {
		return err
	}
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return err
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, "pgx5://"+strings.TrimPrefix(strings.TrimPrefix(url, "postgres://"), "postgresql://"))
	if err != nil {
		return err
	}
	defer m.Close()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}

func pool(ctx context.Context) (*pgxpool.Pool, error) {
	url, err := databaseURL()
	if err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 10
	return pgxpool.NewWithConfig(ctx, cfg)
}

func serve(log *slog.Logger) error {
	if err := runMigrations(); err != nil {
		return fmt.Errorf("migratsiya: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	p, err := pool(ctx)
	if err != nil {
		return err
	}
	defer p.Close()
	o, err := origins()
	if err != nil {
		return err
	}
	c := core.New(p, agentapi.NewClient(env("AGENT_SOCKET", "/run/slens/agent.sock")), log)
	srv := &http.Server{
		Addr:              env("LISTEN", ":8080"),
		Handler:           web.New(c, log, web.NewMCP(c, o), o),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	// Tahlilçi navbati (project_ask): server tóxtaganda workerlar tugaşi kutiladi.
	asks := make(chan struct{})
	go func() {
		defer close(asks)
		c.RunAskWorkers(ctx)
	}()
	defer func() { <-asks }()
	log.Info("lens tayyor", "addr", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		stop()
		return err
	}
	return nil
}

// adminCreate — birinçi admin (parol stdin ning birinçi qatoridan).
func adminCreate(args []string) error {
	if len(args) == 0 || args[0] != "create" {
		return errors.New("işlatiş: lens admin create --login L --name N  (parol — stdin)")
	}
	fs := flag.NewFlagSet("admin create", flag.ContinueOnError)
	login := fs.String("login", "", "login")
	name := fs.String("name", "", "ism")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *login == "" || *name == "" {
		return errors.New("--login va --name kerak")
	}
	if err := runMigrations(); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Parol (bir qator):")
	pw, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && pw == "" {
		return errors.New("parol óqilmadi")
	}
	pw = strings.TrimRight(pw, "\r\n")
	if err := core.ValidatePassword(pw); err != nil {
		return err
	}
	hash, err := core.HashPassword(pw)
	if err != nil {
		return err
	}
	ctx := context.Background()
	p, err := pool(ctx)
	if err != nil {
		return err
	}
	defer p.Close()
	if _, err := db.New(p).CreateUser(ctx, db.CreateUserParams{Login: *login, Name: *name, PasswordHash: hash, IsAdmin: true}); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Admin yaratildi: %s\n", *login)
	return nil
}

func healthcheck() error {
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1" + env("LISTEN", ":8080") + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}
