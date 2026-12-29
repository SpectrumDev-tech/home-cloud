package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/SpectrumDev-tech/home-cloud/internal/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("not found")

type AuthRepo struct {
	pool *pgxpool.Pool
}

func NewAuthRepo(pool *pgxpool.Pool) *AuthRepo {
	return &AuthRepo{pool: pool}
}

func (r *AuthRepo) CreateUser(ctx context.Context, login, passwordHash string) (*models.User, error) {
	var u models.User
	err := r.pool.QueryRow(ctx, `
		INSERT INTO users (login, password_hash)
		VALUES ($1, $2)
		RETURNING id, login, password_hash, created_at
		`, login, passwordHash).Scan(&u.ID, &u.Login, &u.PasswordHash, &u.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("create user: %v", err)
	}

	return &u, nil
}

func (r *AuthRepo) GetUserByLogin(ctx context.Context, login string) (*models.User, error) {
	var u models.User
	err := r.pool.QueryRow(ctx, `
		SELECT id, login, password_hash, created_at
		FROM users
		WHERE login = $1
	`, login).Scan(&u.ID, &u.Login, &u.PasswordHash, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}
	return &u, nil
}

func (r *AuthRepo) CreateDevice(ctx context.Context, userID uuid.UUID, deviceName, refreshHash string) (*models.Device, error) {
	var d models.Device
	err := r.pool.QueryRow(ctx, `
		INSERT INTO devices (user_id, device_name, refresh_token_hash)
		VALUES ($1, $2, $3)
		RETURNING id, user_id, device_name, refresh_token_hash, created_at, last_seen_at
	`, userID, deviceName, refreshHash).Scan(
		&d.ID, &d.UserID, &d.DeviceName, &d.RefreshTokenHash, &d.CreatedAt, &d.LastSeenAt,
	)
	if err != nil {
		return nil, fmt.Errorf("create device: %w", err)
	}
	return &d, nil
}

func (r *AuthRepo) GetDeviceByRefreshHash(ctx context.Context, refreshHash string) (*models.Device, error) {
	var d models.Device
	err := r.pool.QueryRow(ctx, `
		SELECT id, user_id, device_name, refresh_token_hash, created_at, last_seen_at
		FROM devices
		WHERE refresh_token_hash = $1
	`, refreshHash).Scan(
		&d.ID, &d.UserID, &d.DeviceName, &d.RefreshTokenHash, &d.CreatedAt, &d.LastSeenAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get device: %w", err)
	}
	return &d, nil
}

func (r *AuthRepo) RotateDeviceRefresh(ctx context.Context, deviceID uuid.UUID, newRefreshHash string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE devices
		SET refresh_token_hash = $1, last_seen_at = NOW()
		WHERE id = $2
	`, newRefreshHash, deviceID)
	if err != nil {
		return fmt.Errorf("rotate refresh: %w", err)
	}
	return nil
}

func (r *AuthRepo) ListDevicesByUser(ctx context.Context, userID uuid.UUID) ([]models.Device, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_id, device_name, created_at, last_seen_at
		FROM devices
		WHERE user_id = $1
		ORDER BY last_seen_at DESC
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	defer rows.Close()

	devices := make([]models.Device, 0)
	for rows.Next() {
		var d models.Device
		if err := rows.Scan(&d.ID, &d.UserID, &d.DeviceName, &d.CreatedAt, &d.LastSeenAt); err != nil {
			return nil, fmt.Errorf("scan device: %w", err)
		}
		devices = append(devices, d)
	}
	return devices, rows.Err()
}

func (r *AuthRepo) DeleteDevice(ctx context.Context, userID, deviceID uuid.UUID) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		DELETE FROM devices
		WHERE id = $1 AND user_id = $2
	`, deviceID, userID)
	if err != nil {
		return false, fmt.Errorf("delete device: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}
