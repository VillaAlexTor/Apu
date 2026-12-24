package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/VillaAlexTor/Apu/backend/internal/database"
	"github.com/VillaAlexTor/Apu/backend/internal/maintenance"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	apply := flag.Bool("apply", false, "Eliminar el lote vencido. Sin esta opción solo se muestran los recuentos.")
	size := flag.Int("batch-size", 500, "Máximo de filas por categoría (1 a 1000).")
	interval := flag.Duration("interval", 0, "Espera entre ciclos, de 1m a 24h. Cero ejecuta un único lote.")
	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "apu-maintenance")
	url := strings.TrimSpace(os.Getenv("APU_DATABASE_URL"))
	if flag.NArg() != 0 || *size < 1 || *size > maintenance.MaxBatch || url == "" || !validInterval(*interval) {
		logger.Error("expected APU_DATABASE_URL, batch size 1..1000, interval 0 or 1m..24h, no positional arguments")
		os.Exit(2)
	}
	cfg, err := database.ParseConfig(url, os.Getenv("APU_ENV"))
	if err != nil {
		logger.Error("invalid database configuration", "error", err)
		os.Exit(2)
	}
	cfg.ConnConfig.RuntimeParams["application_name"] = "apu-maintenance"
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !schedule(ctx, *interval, *apply, func(ctx context.Context) (bool, bool) { return run(ctx, logger, cfg, *size, *apply) }) {
		os.Exit(1)
	}
}

func validInterval(d time.Duration) bool {
	return d == 0 || (d >= time.Minute && d <= 24*time.Hour)
}

// One-shot invocations and previews never chain batches. For scheduled
// deletions, bound catch-up work even if the source is growing continually.
func schedule(ctx context.Context, interval time.Duration, apply bool, batch func(context.Context) (full, ok bool)) bool {
	for ctx.Err() == nil {
		for range 12 {
			full, ok := batch(ctx)
			if ctx.Err() != nil {
				return true
			}
			if interval == 0 || !ok {
				return ok
			}
			if !apply || !full {
				break
			}
		}
		select {
		case <-ctx.Done():
			return true
		case <-time.After(interval):
		}
	}
	return true
}

func run(parent context.Context, logger *slog.Logger, cfg *pgxpool.Config, size int, apply bool) (bool, bool) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	// Never migrate the database implicitly, including in preview mode.
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err == nil {
		defer pool.Close()
		counts, err := maintenance.Expire(ctx, pool, size, apply)
		if err == nil {
			full := false
			for _, n := range counts {
				full = full || n == int64(size)
			}
			logger.Info("maintenance.batch", "apply", apply, "success", true, "limit", size, "at_limit", full, "rows", counts, "duration_ms", time.Since(start).Milliseconds())
			return full, true
		}
	}
	// Driver errors may include connection details or row contents.
	if parent.Err() == nil {
		logger.Error("maintenance.batch", "apply", apply, "success", false, "duration_ms", time.Since(start).Milliseconds())
	}
	return false, false
}
