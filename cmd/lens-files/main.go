// lens-files — proyekt fayllari (internal/files): faqat fayllar papkasi va backend bilan umumiy unix socket; tarmoq,
// SSH kaliti, docker va agent socketi yöq.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/shranet/lens-backend/internal/files"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	maxFile, err1 := strconv.ParseInt(env("FILES_MAX_FILE_MB", "1024"), 10, 64)
	maxProject, err2 := strconv.ParseInt(env("FILES_MAX_PROJECT_GB", "5"), 10, 64)
	if err1 != nil || err2 != nil || maxFile < 1 || maxProject < 1 {
		log.Error("FILES_MAX_FILE_MB / FILES_MAX_PROJECT_GB yaroqsiz")
		os.Exit(2)
	}
	s, err := files.Open(env("FILES_DIR", "/data"), maxFile<<20, maxProject<<30)
	if err != nil {
		log.Error("fayllar papkasi", "err", err)
		os.Exit(1)
	}
	defer s.Close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := files.Serve(ctx, env("FILES_SOCKET", "/run/slens-files/files.sock"), files.Handler(s, log)); err != nil {
		log.Error("files", "err", err)
		os.Exit(1)
	}
}
