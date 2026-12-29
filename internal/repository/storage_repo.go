package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/SpectrumDev-tech/home-cloud/internal/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type StorageRepo struct {
	pool *pgxpool.Pool
}

type FileKeys struct {
	StorageKey   string
	ThumbnailKey *string
}

func NewStorageRepo(pool *pgxpool.Pool) *StorageRepo {
	return &StorageRepo{pool: pool}
}

func (r *StorageRepo) CreateFolder(ctx context.Context, userID uuid.UUID, parentID *uuid.UUID, name string) (*models.Folder, error) {
	var f models.Folder
	err := r.pool.QueryRow(ctx, `
		INSERT INTO folders (user_id, parent_id, name)
		VALUES ($1, $2, $3)
		RETURNING id, user_id, parent_id, name, created_at
	`, userID, parentID, name).Scan(&f.ID, &f.UserID, &f.ParentID, &f.Name, &f.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("create folder: %w", err)
	}

	return &f, nil
}

func (r *StorageRepo) ListFolders(ctx context.Context, userID uuid.UUID, parentID *uuid.UUID) ([]models.Folder, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_id, parent_id, name, created_at
		FROM folders
		WHERE user_id = $1 AND parent_id IS NOT DISTINCT FROM $2
		ORDER BY name ASC
	`, userID, parentID)

	if err != nil {
		return nil, fmt.Errorf("list folders: %w", err)
	}
	defer rows.Close()

	res := make([]models.Folder, 0)
	for rows.Next() {
		var f models.Folder
		if err := rows.Scan(&f.ID, &f.UserID, &f.ParentID, &f.Name, &f.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan folder: %w", err)
		}
		res = append(res, f)
	}
	return res, rows.Err()
}

func (r *StorageRepo) MoveFolder(ctx context.Context, userID uuid.UUID, folderID uuid.UUID, newParentID *uuid.UUID) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE folders
		SET parent_id = $1
		WHERE id = $2 AND user_id = $3
	`, newParentID, folderID, userID)
	if err != nil {
		return false, fmt.Errorf("move folder: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *StorageRepo) DeleteFolder(ctx context.Context, userID, folderID uuid.UUID) ([]FileKeys, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		WITH RECURSIVE tree AS (
			SELECT id FROM folders WHERE id = $1 AND user_id = $2
			UNION ALL
			SELECT f.id FROM folders f
			INNER JOIN tree t ON f.parent_id = t.id
			WHERE f.user_id = $2
		)
		SELECT fi.storage_key, fi.thumbnail_key
		FROM files fi
		INNER JOIN tree t ON fi.folder_id = t.id
		WHERE fi.user_id = $2
	`, folderID, userID)
	if err != nil {
		return nil, fmt.Errorf("collect folder files: %w", err)
	}

	var keys []FileKeys
	for rows.Next() {
		var k FileKeys
		if err := rows.Scan(&k.StorageKey, &k.ThumbnailKey); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan file keys: %w", err)
		}
		keys = append(keys, k)
	}
	rows.Close()

	tag, err := tx.Exec(ctx, `
		DELETE FROM folders
		WHERE id = $1 AND user_id = $2
	`, folderID, userID)
	if err != nil {
		return nil, fmt.Errorf("delete folder: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}
	return keys, nil
}

func (r *StorageRepo) CreateFile(ctx context.Context, userID uuid.UUID, folderID *uuid.UUID, originalName, storageKey, mimeType string, sizeBytes int64) (*models.File, error) {
	var f models.File
	err := r.pool.QueryRow(ctx, `
		INSERT INTO files (user_id, folder_id, original_name, storage_key, mime_type, size_bytes)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, user_id, folder_id, original_name, storage_key, mime_type, size_bytes, created_at
	`, userID, folderID, originalName, storageKey, mimeType, sizeBytes).Scan(
		&f.ID, &f.UserID, &f.FolderID, &f.OriginalName, &f.StorageKey, &f.MimeType, &f.SizeBytes, &f.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("create file: %w", err)
	}

	return &f, nil
}

func (r *StorageRepo) ListFiles(ctx context.Context, userID uuid.UUID, folderID *uuid.UUID) ([]models.File, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_id, folder_id, original_name, storage_key, thumbnail_key, mime_type, size_bytes, created_at
		FROM files
		WHERE user_id = $1 AND folder_id IS NOT DISTINCT FROM $2
		ORDER BY original_name ASC
	`, userID, folderID)
	if err != nil {
		return nil, fmt.Errorf("list files: %w", err)
	}
	defer rows.Close()

	res := make([]models.File, 0)
	for rows.Next() {
		var f models.File
		if err := rows.Scan(
			&f.ID, &f.UserID, &f.FolderID, &f.OriginalName, &f.StorageKey, &f.ThumbnailKey, &f.MimeType, &f.SizeBytes, &f.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan file: %w", err)
		}
		f.HasThumbnail = f.ThumbnailKey != nil && *f.ThumbnailKey != ""
		res = append(res, f)
	}
	return res, rows.Err()
}

func (r *StorageRepo) GetFile(ctx context.Context, userID, fileID uuid.UUID) (*models.File, error) {
	var f models.File
	err := r.pool.QueryRow(ctx, `
		SELECT id, user_id, folder_id, original_name, storage_key, thumbnail_key, mime_type, size_bytes, created_at
		FROM files
		WHERE id = $1 AND user_id = $2
	`, fileID, userID).Scan(
		&f.ID, &f.UserID, &f.FolderID, &f.OriginalName, &f.StorageKey, &f.ThumbnailKey, &f.MimeType, &f.SizeBytes, &f.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get file: %w", err)
	}
	f.HasThumbnail = f.ThumbnailKey != nil && *f.ThumbnailKey != ""
	return &f, nil
}

func (r *StorageRepo) MoveFile(ctx context.Context, userID, fileID uuid.UUID, newFolderID *uuid.UUID) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE files
		SET folder_id = $1
		WHERE id = $2 AND user_id = $3
	`, newFolderID, fileID, userID)
	if err != nil {
		return false, fmt.Errorf("move file: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *StorageRepo) DeleteFile(ctx context.Context, userID, fileID uuid.UUID) (*FileKeys, error) {
	var k FileKeys
	err := r.pool.QueryRow(ctx, `
		DELETE FROM files
		WHERE id = $1 AND user_id = $2
		RETURNING storage_key, thumbnail_key
	`, fileID, userID).Scan(&k.StorageKey, &k.ThumbnailKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("delete file: %w", err)
	}
	return &k, nil
}

func (r *StorageRepo) SetThumbnailKey(ctx context.Context, fileID uuid.UUID, thumbKey string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE files SET thumbnail_key = $1 WHERE id = $2
	`, thumbKey, fileID)
	return err
}
