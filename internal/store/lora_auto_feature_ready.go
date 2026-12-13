package store

import (
	"context"

	"ai-access-gateway/internal/database"
)

// Both workers use the same release identities. Check the active search path,
// including isolated test schemas, without hashing the DDL on every poll.
var autoLoraMigrations = database.AutoLoraMigrations()

func (s *Store) AutoLoraFeatureSchemaReady(ctx context.Context) (bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT version,name,checksum FROM schema_migrations
		WHERE version BETWEEN $1 AND $2 ORDER BY version`,
		autoLoraMigrations[0].Version, autoLoraMigrations[len(autoLoraMigrations)-1].Version)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	i := 0
	for rows.Next() {
		var m database.MigrationRecord
		if err := rows.Scan(&m.Version, &m.Name, &m.Checksum); err != nil {
			return false, err
		}
		if i >= len(autoLoraMigrations) || m != autoLoraMigrations[i] {
			return false, nil
		}
		i++
	}
	return i == len(autoLoraMigrations) && rows.Err() == nil, rows.Err()
}
