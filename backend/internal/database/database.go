package database

import (
	"context"
	"crypto/tls"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrations embed.FS

// ParseConfig checks the driver's effective settings, including environment
// defaults and every fallback, before even the first migration connection.
func ParseConfig(databaseURL, environment string) (*pgxpool.Config, error) {
	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil || strings.TrimSpace(databaseURL) == "" {
		// Driver errors can contain credentials and connection parameters.
		return nil, errors.New("invalid APU_DATABASE_URL")
	}
	switch strings.TrimSpace(environment) {
	case "", "local", "test", "ci":
		return poolConfig, nil
	case "staging", "production":
	default:
		return nil, errors.New("unsupported APU_ENV")
	}
	verified := func(host string, port uint16, cfg *tls.Config) bool {
		network, _ := pgconn.NetworkAddress(host, port)
		return network == "unix" || (cfg != nil && !cfg.InsecureSkipVerify && cfg.ServerName != "" && cfg.ServerName == host)
	}
	conn := poolConfig.ConnConfig
	transportErr := errors.New("staging and production require sslmode=verify-full on every PostgreSQL TCP connection")
	if !verified(conn.Host, conn.Port, conn.TLSConfig) {
		return nil, transportErr
	}
	for _, fallback := range conn.Fallbacks {
		if !verified(fallback.Host, fallback.Port, fallback.TLSConfig) {
			return nil, transportErr
		}
	}
	// Keep runtime and migration objects in the same explicitly selected schema.
	conn.RuntimeParams["search_path"] = "public"
	return poolConfig, nil
}

func Open(ctx context.Context, poolConfig *pgxpool.Config) (*pgxpool.Pool, error) {
	if err := migrate(ctx, poolConfig); err != nil {
		return nil, err
	}
	return connect(ctx, poolConfig)
}

func connect(ctx context.Context, poolConfig *pgxpool.Config) (*pgxpool.Pool, error) {
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("open database pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}

func migrate(ctx context.Context, config *pgxpool.Config) error {
	db := stdlib.OpenDB(*config.ConnConfig)
	defer db.Close()

	provider, err := MigrationProvider(db)
	if err != nil {
		return err
	}
	// Goose's Up first runs HasPending without the session lock. Bootstrap
	// the version table through a locked call before that initial read.
	if _, err := provider.GetDBVersion(ctx); err != nil {
		return fmt.Errorf("initialize migration history: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

// MigrationProvider avoids process-global configuration and serializes DDL
// when multiple API or administration processes start together.
func MigrationProvider(db *sql.DB) (*goose.Provider, error) {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, err
	}
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 60))
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectPostgres, db, files, goose.WithSessionLocker(locker))
}
