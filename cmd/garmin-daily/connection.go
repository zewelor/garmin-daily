package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

func databaseConfig(getenv func(string) string) (*pgx.ConnConfig, error) {
	values := make(map[string]string)
	for _, key := range []string{"DB_HOST", "DB_NAME", "DB_USER", "DB_PASSWORD"} {
		values[key] = getenv(key)
		if strings.TrimSpace(values[key]) == "" {
			return nil, fmt.Errorf("%s is required", key)
		}
	}
	port := getenv("DB_PORT")
	if port == "" {
		port = "5432"
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return nil, errors.New("DB_PORT must be between 1 and 65535")
	}
	mode := getenv("DB_SSLMODE")
	switch mode {
	case "":
		mode = "require"
	case "disable", "require", "verify-ca", "verify-full":
	default:
		return nil, errors.New("DB_SSLMODE must be disable, require, verify-ca or verify-full")
	}
	quote := func(value string) string {
		return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(value) + "'"
	}
	dsn := "host=" + quote(values["DB_HOST"]) + " port=" + port +
		" dbname=" + quote(values["DB_NAME"]) + " user=" + quote(values["DB_USER"]) +
		" password=" + quote(values["DB_PASSWORD"]) + " sslmode=" + mode
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection settings")
	}
	return config, nil
}
