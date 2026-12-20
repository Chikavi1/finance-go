package database

import (
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/agnathor/finances-go/internal/config"
)

func TestPostgresURLPreservesConnectionComponents(t *testing.T) {
	cfg := config.DatabaseConfig{
		Host:     "2001:db8::1",
		Port:     "5432",
		User:     "user@domain",
		Password: "pass:/?#%$",
		Name:     "db name",
		SSLMode:  "require",
	}

	connectionURL := postgresURL(cfg)
	poolCfg, err := pgxpool.ParseConfig(connectionURL)
	if err != nil {
		t.Fatal(err)
	}
	if poolCfg.ConnConfig.Host != cfg.Host || poolCfg.ConnConfig.Port != 5432 ||
		poolCfg.ConnConfig.User != cfg.User || poolCfg.ConnConfig.Password != cfg.Password ||
		poolCfg.ConnConfig.Database != cfg.Name {
		t.Fatal("connection components were not preserved")
	}
	parsed, err := url.Parse(connectionURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("sslmode") != cfg.SSLMode {
		t.Fatal("SSL mode was not preserved")
	}
}
