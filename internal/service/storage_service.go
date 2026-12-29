package service

import (
	"context"
	"fmt"
	"io"
	"log"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/SpectrumDev-tech/home-cloud/internal/models"
	"github.com/SpectrumDev-tech/home-cloud/internal/repository"
	"github.com/google/uuid"
)

type DirectoryListing struct {
	Folders []models.Folder `json:"folders"`
	Files   []models.File   `json:"files"`
}

type StorageService struct {
	repo    *repository.StorageRepo
	rootDir string
}

func NewStorageService(repo *repository.StorageRepo, rootDir string) *StorageService {
	return &StorageService{
		repo:    repo,
		rootDir: rootDir,
	}
}

func (s *StorageService) ListDirectory(ctx context.Context, userID uuid.UUID, folderID *uuid.UUID) (*DirectoryListing, error) {
	folders, err := s.repo.ListFolders(ctx, userID, folderID)
	if err != nil {
		return nil, err
	}
	files, err := s.repo.ListFiles(ctx, userID, folderID)
	if err != nil {
		return nil, err
	}
	return &DirectoryListing{Folders: folders, Files: files}, nil
}

func (s *StorageService) CreateFolder(ctx context.Context, userID uuid.UUID, parentID *uuid.UUID, name string) (*models.Folder, error) {
	return s.repo.CreateFolder(ctx, userID, parentID, strings.TrimSpace(name))
}

func (s *StorageService) MoveFolder(ctx context.Context, userID, folderID uuid.UUID, newParentID *uuid.UUID) (bool, error) {
	if newParentID != nil && *newParentID == folderID {
		return false, fmt.Errorf("cannot move folder into itself")
	}
	return s.repo.MoveFolder(ctx, userID, folderID, newParentID)
}

func (s *StorageService) DeleteFolder(ctx context.Context, userID, folderID uuid.UUID) error {
	keys, err := s.repo.DeleteFolder(ctx, userID, folderID)
	if err != nil {
		return err
	}
	for _, k := range keys {
		s.removeFileKeys(k)
	}
	return nil
}

func (s *StorageService) UploadFile(ctx context.Context, userID uuid.UUID, folderID *uuid.UUID, originalName, contentType string, src io.Reader) (*models.File, error) {
	safeName := filepath.Base(originalName)
	ext := strings.ToLower(filepath.Ext(safeName))
	storageKey := uuid.New().String() + ext
	diskPath := filepath.Join(s.rootDir, storageKey)

	dst, err := os.Create(diskPath)
	if err != nil {
		return nil, fmt.Errorf("create file on disk: %w", err)
	}

	sizeBytes, err := io.Copy(dst, src)
	closeErr := dst.Close()
	if err != nil {
		_ = os.Remove(diskPath)
		return nil, fmt.Errorf("write file to disk: %w", err)
	}
	if closeErr != nil {
		_ = os.Remove(diskPath)
		return nil, fmt.Errorf("close file: %w", closeErr)
	}

	if contentType == "" || contentType == "application/octet-stream" {
		if detected := mime.TypeByExtension(ext); detected != "" {
			contentType = detected
		} else {
			contentType = "application/octet-stream"
		}
	}

	fileMeta, err := s.repo.CreateFile(ctx, userID, folderID, safeName, storageKey, contentType, sizeBytes)
	if err != nil {
		_ = os.Remove(diskPath)
		return nil, err
	}

	if contentType == "image/jpeg" || contentType == "image/png" {
		thumbKey := uuid.New().String() + ".jpg"
		thumbPath := filepath.Join(s.rootDir, "thumbs", thumbKey)
		if err := generateThumbnail(diskPath, thumbPath, 320); err != nil {
			log.Printf("thumbnail error for %s: %v", fileMeta.ID, err)
		} else if err := s.repo.SetThumbnailKey(ctx, fileMeta.ID, thumbKey); err != nil {
			_ = os.Remove(thumbPath)
			log.Printf("save thumbnail key error for %s: %v", fileMeta.ID, err)
		} else {
			fileMeta.ThumbnailKey = &thumbKey
			fileMeta.HasThumbnail = true
		}
	}

	return fileMeta, nil
}

func (s *StorageService) OpenFile(ctx context.Context, userID, fileID uuid.UUID) (*models.File, *os.File, error) {
	meta, err := s.repo.GetFile(ctx, userID, fileID)
	if err != nil {
		return nil, nil, err
	}

	f, err := os.Open(filepath.Join(s.rootDir, meta.StorageKey))
	if err != nil {
		return nil, nil, fmt.Errorf("open file from disk: %w", err)
	}
	return meta, f, nil
}

func (s *StorageService) OpenThumbnail(ctx context.Context, userID, fileID uuid.UUID) (*os.File, error) {
	meta, err := s.repo.GetFile(ctx, userID, fileID)
	if err != nil {
		return nil, err
	}
	if meta.ThumbnailKey == nil || *meta.ThumbnailKey == "" {
		return nil, repository.ErrNotFound
	}
	return os.Open(filepath.Join(s.rootDir, "thumbs", *meta.ThumbnailKey))
}

func (s *StorageService) MoveFile(ctx context.Context, userID, fileID uuid.UUID, newFolderID *uuid.UUID) (bool, error) {
	return s.repo.MoveFile(ctx, userID, fileID, newFolderID)
}

func (s *StorageService) DeleteFile(ctx context.Context, userID, fileID uuid.UUID) error {
	keys, err := s.repo.DeleteFile(ctx, userID, fileID)
	if err != nil {
		return err
	}
	s.removeFileKeys(*keys)
	return nil
}

func (s *StorageService) removeFileKeys(k repository.FileKeys) {
	_ = os.Remove(filepath.Join(s.rootDir, k.StorageKey))
	if k.ThumbnailKey != nil && *k.ThumbnailKey != "" {
		_ = os.Remove(filepath.Join(s.rootDir, "thumbs", *k.ThumbnailKey))
	}
}
