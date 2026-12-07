package store

import (
	"context"
	"errors"
)

var ErrCharacterDatasetAccess = errors.New("character dataset access is not granted")

func (s *Store) CharacterDatasetAccess(ctx context.Context, userID int64) (bool, error) {
	var granted bool
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(a.granted, u.role='admin')
		FROM users u LEFT JOIN character_dataset_access a ON a.user_id=u.id WHERE u.id=$1`, userID).Scan(&granted)
	return granted, err
}

func (s *Store) SetCharacterDatasetAccess(ctx context.Context, userID int64, granted bool) (bool, error) {
	result, err := s.db.ExecContext(ctx, `INSERT INTO character_dataset_access(user_id,granted)
		SELECT id,$2 FROM users WHERE id=$1 FOR UPDATE
		ON CONFLICT(user_id) DO UPDATE SET granted=EXCLUDED.granted
		WHERE character_dataset_access.granted IS DISTINCT FROM EXCLUDED.granted`, userID, granted)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}
