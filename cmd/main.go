package main

import (
	"log/slog"
	"net/http"
	"os"

	"github.com/danecwalker/syncable/repos"
	"github.com/danecwalker/syncable/web"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{}))
	repo := repos.NewMemory()
	httpAPI := web.NewHTTP(repo, logger)

	mux := http.NewServeMux()
	httpAPI.RegisterRoutes(mux)

	logger.Info("listening", "addr", ":8080")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		logger.Error("server exit", "err", err)
	}
}
