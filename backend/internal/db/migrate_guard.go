package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

type migrationFile struct {
	version  int64
	filename string
	sha256   string
}

func embeddedMigrations() ([]migrationFile, error) {
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migrationFile
	for _, e := range entries {
		name := e.Name()
		i := strings.IndexByte(name, '_')
		if i <= 0 || !strings.HasSuffix(name, ".sql") {
			continue
		}
		v, err := strconv.ParseInt(name[:i], 10, 64)
		if err != nil {
			continue
		}
		body, err := fs.ReadFile(migrations, "migrations/"+name)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(body)
		out = append(out, migrationFile{version: v, filename: name, sha256: hex.EncodeToString(sum[:])})
	}
	return out, nil
}

// MigrationFile is one migration embedded in this build, with the sha256 that
// migration_checksums records for it.
type MigrationFile struct {
	Version          int64
	Filename, SHA256 string
}

// MigrationFiles lists the migrations embedded in this build, in version order.
func MigrationFiles() ([]MigrationFile, error) {
	files, err := embeddedMigrations()
	if err != nil {
		return nil, err
	}
	out := make([]MigrationFile, len(files))
	for i, f := range files {
		out[i] = MigrationFile{Version: f.version, Filename: f.filename, SHA256: f.sha256}
	}
	return out, nil
}

func checksumTableReady(ctx context.Context, conn *sql.Conn) (bool, error) {
	var ready bool
	err := conn.QueryRowContext(ctx, `SELECT to_regclass('public.migration_checksums') IS NOT NULL`).Scan(&ready)
	return ready, err
}

// refuseEditedMigrations stops the upgrade when a recorded checksum no longer matches
// the embedded file. A database that has not yet reached the checksum table is left
// for goose to upgrade; the checksums are recorded after that upgrade.
func refuseEditedMigrations(ctx context.Context, conn *sql.Conn) error {
	ready, err := checksumTableReady(ctx, conn)
	if err != nil || !ready {
		return err
	}
	files, err := embeddedMigrations()
	if err != nil {
		return err
	}
	byVersion := map[int64]migrationFile{}
	for _, f := range files {
		byVersion[f.version] = f
	}
	rows, err := conn.QueryContext(ctx, `SELECT version_id, filename, sha256 FROM migration_checksums ORDER BY version_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var version int64
		var filename, sum string
		if err := rows.Scan(&version, &filename, &sum); err != nil {
			return err
		}
		file, ok := byVersion[version]
		if !ok || file.filename != filename || file.sha256 != sum {
			return fmt.Errorf("migration history changed: version %d", version)
		}
	}
	return rows.Err()
}

func recordMigrationChecksums(ctx context.Context, conn *sql.Conn) error {
	ready, err := checksumTableReady(ctx, conn)
	if err != nil || !ready {
		return err
	}
	files, err := embeddedMigrations()
	if err != nil {
		return err
	}
	applied := map[int64]bool{}
	rows, err := conn.QueryContext(ctx, `SELECT version_id FROM goose_db_version WHERE is_applied AND version_id > 0`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var version int64
		if err := rows.Scan(&version); err != nil {
			rows.Close()
			return err
		}
		applied[version] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, file := range files {
		if !applied[file.version] {
			continue
		}
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO migration_checksums (version_id, filename, sha256)
			VALUES ($1, $2, $3)
			ON CONFLICT (version_id) DO NOTHING`, file.version, file.filename, file.sha256); err != nil {
			return err
		}
	}
	return nil
}
