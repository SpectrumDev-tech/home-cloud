package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"

	"github.com/SpectrumDev-tech/home-cloud/internal/repository"
	"github.com/SpectrumDev-tech/home-cloud/internal/service"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type StorageHandler struct {
	storage *service.StorageService
}

func NewStorageHandler(storage *service.StorageService) *StorageHandler {
	return &StorageHandler{storage: storage}
}

type createFolderRequest struct {
	Name     string     `json:"name"`
	ParentID *uuid.UUID `json:"parent_id"`
}

type moveFolderRequest struct {
	ParentID *uuid.UUID `json:"parent_id"`
}

type moveFileRequest struct {
	FolderID *uuid.UUID `json:"folder_id"`
}

func (h *StorageHandler) ListItems(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var folderID *uuid.UUID
	if raw := r.URL.Query().Get("folder_id"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid folder_id")
			return
		}
		folderID = &parsed
	}

	listing, err := h.storage.ListDirectory(r.Context(), userID, folderID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list directory")
		return
	}
	writeJSON(w, http.StatusOK, listing)
}

func (h *StorageHandler) CreateFolder(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req createFolderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	folder, err := h.storage.CreateFolder(r.Context(), userID, req.ParentID, req.Name)
	if err != nil {
		writeError(w, http.StatusConflict, "could not create folder")
		return
	}
	writeJSON(w, http.StatusCreated, folder)
}

func (h *StorageHandler) MoveFolder(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	folderID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid folder id")
		return
	}

	var req moveFolderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	moved, err := h.storage.MoveFolder(r.Context(), userID, folderID, req.ParentID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !moved {
		writeError(w, http.StatusNotFound, "folder not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *StorageHandler) DeleteFolder(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	folderID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid folder id")
		return
	}

	err = h.storage.DeleteFolder(r.Context(), userID, folderID)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(w, http.StatusNotFound, "folder not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete folder")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *StorageHandler) UploadFile(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}

	var folderID *uuid.UUID
	if raw := r.FormValue("folder_id"); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid folder_id")
			return
		}
		folderID = &parsed
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file field is required")
		return
	}
	defer file.Close()

	contentType := header.Header.Get("Content-Type")
	meta, err := h.storage.UploadFile(r.Context(), userID, folderID, header.Filename, contentType, file)
	if err != nil {
		log.Printf("upload file error: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to upload file")
		return
	}
	writeJSON(w, http.StatusCreated, meta)
}

func (h *StorageHandler) DownloadFile(w http.ResponseWriter, r *http.Request) {
	h.serveFile(w, r, true)
}

func (h *StorageHandler) StreamFile(w http.ResponseWriter, r *http.Request) {
	h.serveFile(w, r, false)
}

func (h *StorageHandler) GetThumbnail(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	fileID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}

	f, err := h.storage.OpenThumbnail(r.Context(), userID, fileID)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(w, http.StatusNotFound, "thumbnail not available")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to open thumbnail")
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = io.Copy(w, f)
}

func (h *StorageHandler) serveFile(w http.ResponseWriter, r *http.Request, asAttachment bool) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	fileID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}

	meta, f, err := h.storage.OpenFile(r.Context(), userID, fileID)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to open file")
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", meta.MimeType)
	if asAttachment {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, meta.OriginalName))
	} else {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, meta.OriginalName))
	}

	http.ServeContent(w, r, meta.OriginalName, meta.CreatedAt, f)
}

func (h *StorageHandler) MoveFile(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	fileID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}

	var req moveFileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	moved, err := h.storage.MoveFile(r.Context(), userID, fileID, req.FolderID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to move file")
		return
	}
	if !moved {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *StorageHandler) DeleteFile(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	fileID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}

	err = h.storage.DeleteFile(r.Context(), userID, fileID)
	if errors.Is(err, repository.ErrNotFound) {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete file")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
