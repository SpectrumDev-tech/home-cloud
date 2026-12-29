package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SpectrumDev-tech/home-cloud/internal/config"
	"github.com/SpectrumDev-tech/home-cloud/internal/handler"
	"github.com/SpectrumDev-tech/home-cloud/internal/repository"
	"github.com/SpectrumDev-tech/home-cloud/internal/service"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	cfg := config.MustLoad()

	if err := os.MkdirAll(cfg.Storage.RootDir, 0o755); err != nil {
		log.Fatalf("failed to create storage directory: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, cfg.Database.DSN)

	if err != nil {
		log.Fatalf("failed connected to database: %v", err)
	}

	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("db ping error: %v", err)
	}

	authRepo := repository.NewAuthRepo(pool)
	authService := service.NewAuthService(authRepo, cfg.Auth.JWTSecret, cfg.Auth.AccessTTL, cfg.Auth.RefreshTTL)
	authHandler := handler.NewAuthHandler(authService)

	storageRepo := repository.NewStorageRepo(pool)
	storageService := service.NewStorageService(storageRepo, cfg.Storage.RootDir)
	storageHandler := handler.NewStorageHandler(storageService)

	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		pingCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := pool.Ping(pingCtx); err != nil {
			http.Error(w, "db unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/register", authHandler.Register)
		r.Post("/auth/login", authHandler.Login)
		r.Post("/auth/refresh", authHandler.Refresh)

		r.Group(func(r chi.Router) {
			r.Use(authHandler.AuthMiddleware)
			r.Get("/devices", authHandler.ListDevices)
			r.Delete("/devices/{id}", authHandler.RevokeDevice)
			r.Get("/items", storageHandler.ListItems)

			r.Post("/folders", storageHandler.CreateFolder)
			r.Patch("/folders/{id}/move", storageHandler.MoveFolder)
			r.Delete("/folders/{id}", storageHandler.DeleteFolder)

			r.Post("/files", storageHandler.UploadFile)
			r.Get("/files/{id}/download", storageHandler.DownloadFile)
			r.Get("/files/{id}/stream", storageHandler.StreamFile)
			r.Get("/files/{id}/thumbnail", storageHandler.GetThumbnail)
			r.Patch("/files/{id}/move", storageHandler.MoveFile)
			r.Delete("/files/{id}", storageHandler.DeleteFile)
		})
	})

	srv := &http.Server{
		Addr:         cfg.Server.Port,
		Handler:      r,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}

	go func() {
		log.Printf("server listening on %s", cfg.Server.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	log.Println("server stopped cleanly")
}
