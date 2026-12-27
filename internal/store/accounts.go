package store

import (
	"context"
	"database/sql"
	"time"
)

func scanAccount(row interface{ Scan(dest ...any) error }) (Account, error) {
	var a Account
	var created, updated string
	var blob []byte
	var desired int
	err := row.Scan(&a.ID, &a.Network, &a.DisplayName, &a.Status, &blob, &a.MetaJSON, &desired, &created, &updated)
	if err != nil {
		return a, err
	}
	a.SessionBlob = blob
	a.DesiredRunning = desired != 0
	a.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	a.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return a, nil
}

func (s *Store) CreateAccount(ctx context.Context, a Account) error {
	if a.MetaJSON == "" {
		a.MetaJSON = "{}"
	}
	if a.Status == "" {
		a.Status = "disconnected"
	}
	desired := 0
	if a.DesiredRunning {
		desired = 1
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO accounts(id, network, display_name, status, session_blob, meta_json, desired_running)
		VALUES(?, ?, ?, ?, ?, ?, ?)
	`, a.ID, a.Network, a.DisplayName, a.Status, a.SessionBlob, a.MetaJSON, desired)
	return err
}

func (s *Store) GetAccount(ctx context.Context, id string) (Account, error) {
	row := s.DB.QueryRowContext(ctx, `
		SELECT id, network, display_name, status, session_blob, meta_json, desired_running, created_at, updated_at
		FROM accounts WHERE id = ?
	`, id)
	return scanAccount(row)
}

func (s *Store) ListAccounts(ctx context.Context) ([]Account, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, network, display_name, status, session_blob, meta_json, desired_running, created_at, updated_at
		FROM accounts ORDER BY created_at
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) UpdateAccountStatus(ctx context.Context, id, status string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE accounts SET status = ?, updated_at = ? WHERE id = ?
	`, status, nowUTC(), id)
	return err
}

func (s *Store) SetAccountDesiredRunning(ctx context.Context, id string, running bool) error {
	desired := 0
	if running {
		desired = 1
	}
	_, err := s.DB.ExecContext(ctx, `
		UPDATE accounts SET desired_running = ?, updated_at = ? WHERE id = ?
	`, desired, nowUTC(), id)
	return err
}

func (s *Store) UpdateAccountSession(ctx context.Context, id string, blob []byte) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE accounts SET session_blob = ?, updated_at = ? WHERE id = ?
	`, blob, nowUTC(), id)
	return err
}

func (s *Store) UpdateAccountDisplayName(ctx context.Context, id, name string) error {
	_, err := s.DB.ExecContext(ctx, `
		UPDATE accounts SET display_name = ?, updated_at = ? WHERE id = ?
	`, name, nowUTC(), id)
	return err
}

func (s *Store) DeleteAccount(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM accounts WHERE id = ?`, id)
	return err
}

func (s *Store) GetAccountSession(ctx context.Context, id string) ([]byte, error) {
	var blob []byte
	err := s.DB.QueryRowContext(ctx, `SELECT session_blob FROM accounts WHERE id = ?`, id).Scan(&blob)
	if err == sql.ErrNoRows {
		return nil, err
	}
	return blob, err
}
