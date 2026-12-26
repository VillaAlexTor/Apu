// Command apu-migrate runs once per deployment with a dedicated database owner.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/database"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "apu-migrate")
	env := strings.TrimSpace(os.Getenv("APU_ENV"))
	if len(os.Args) != 1 || (env != "staging" && env != "production") {
		logger.Error("expected staging or production and no arguments")
		os.Exit(2)
	}
	cfg, err := database.ParseConfig(strings.TrimSpace(os.Getenv("APU_DATABASE_URL")), env)
	if err != nil {
		logger.Error("invalid migration database configuration")
		os.Exit(2)
	}
	cfg.ConnConfig.RuntimeParams["application_name"] = "apu-migrate"
	parent, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	if err = database.Prepare(ctx, cfg, os.Getenv("APU_RUNTIME_ROLE")); err != nil {
		// PostgreSQL errors can contain connection details or privileged DDL.
		logger.Error("database preparation failed, check login policy, permissions and release")
		os.Exit(1)
	}
	logger.Info("schema and API permissions ready")
}
