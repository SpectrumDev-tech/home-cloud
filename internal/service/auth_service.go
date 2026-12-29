package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/SpectrumDev-tech/home-cloud/internal/models"
	"github.com/SpectrumDev-tech/home-cloud/internal/repository"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials = errors.New("invalid login or password")
	ErrInvalidToken       = errors.New("invalid or expired token")
)

type AuthTokens struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	DeviceID     uuid.UUID `json:"device_id"`
}

type AuthClaims struct {
	DeviceID string `json:"did"`
	jwt.RegisteredClaims
}

type AuthService struct {
	repo       *repository.AuthRepo
	jwtSecret  []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
}

func NewAuthService(repo *repository.AuthRepo, jwtSecret string, accessTTL, refreshTTL time.Duration) *AuthService {
	return &AuthService{
		repo:       repo,
		jwtSecret:  []byte(jwtSecret),
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
	}
}

func (s *AuthService) Register(ctx context.Context, login, password, deviceName string) (*AuthTokens, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	user, err := s.repo.CreateUser(ctx, login, string(hash))
	if err != nil {
		return nil, err
	}

	return s.issueForNewDevice(ctx, user.ID, deviceName)
}

func (s *AuthService) Login(ctx context.Context, login, password, deviceName string) (*AuthTokens, error) {
	user, err := s.repo.GetUserByLogin(ctx, login)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return nil, ErrInvalidCredentials
	}

	return s.issueForNewDevice(ctx, user.ID, deviceName)
}

func (s *AuthService) Refresh(ctx context.Context, refreshToken string) (*AuthTokens, error) {
	device, err := s.repo.GetDeviceByRefreshHash(ctx, hashToken(refreshToken))
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}

	if time.Since(device.LastSeenAt) > s.refreshTTL {
		_, _ = s.repo.DeleteDevice(ctx, device.UserID, device.ID)
		return nil, ErrInvalidToken
	}

	newRefresh, newRefreshHash, err := generateRefreshToken()
	if err != nil {
		return nil, err
	}

	if err := s.repo.RotateDeviceRefresh(ctx, device.ID, newRefreshHash); err != nil {
		return nil, err
	}

	access, err := s.signAccessToken(device.UserID, device.ID)
	if err != nil {
		return nil, err
	}

	return &AuthTokens{
		AccessToken:  access,
		RefreshToken: newRefresh,
		DeviceID:     device.ID,
	}, nil
}

func (s *AuthService) ParseAccessToken(tokenStr string) (uuid.UUID, uuid.UUID, error) {
	var claims AuthClaims
	token, err := jwt.ParseWithClaims(tokenStr, &claims, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, ErrInvalidToken
		}
		return s.jwtSecret, nil
	})

	if err != nil || !token.Valid {
		return uuid.Nil, uuid.Nil, ErrInvalidToken
	}

	userID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return uuid.Nil, uuid.Nil, ErrInvalidToken
	}
	deviceID, err := uuid.Parse(claims.DeviceID)
	if err != nil {
		return uuid.Nil, uuid.Nil, ErrInvalidToken
	}

	return userID, deviceID, nil
}

func (s *AuthService) ListDevices(ctx context.Context, userID uuid.UUID) ([]models.Device, error) {
	return s.repo.ListDevicesByUser(ctx, userID)
}

func (s *AuthService) RevokeDevice(ctx context.Context, userID, deviceID uuid.UUID) (bool, error) {
	return s.repo.DeleteDevice(ctx, userID, deviceID)
}

func (s *AuthService) issueForNewDevice(ctx context.Context, userID uuid.UUID, deviceName string) (*AuthTokens, error) {
	if deviceName == "" {
		deviceName = "unknown-device"
	}

	refresh, refreshHash, err := generateRefreshToken()
	if err != nil {
		return nil, err
	}

	device, err := s.repo.CreateDevice(ctx, userID, deviceName, refreshHash)
	if err != nil {
		return nil, err
	}

	access, err := s.signAccessToken(userID, device.ID)
	if err != nil {
		return nil, err
	}

	return &AuthTokens{
		AccessToken:  access,
		RefreshToken: refresh,
		DeviceID:     device.ID,
	}, nil
}

func (s *AuthService) signAccessToken(userID, deviceID uuid.UUID) (string, error) {
	now := time.Now()
	claims := AuthClaims{
		DeviceID: deviceID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.accessTTL)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(s.jwtSecret)
}

func generateRefreshToken() (raw string, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate refresh token: %w", err)
	}

	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, hashToken(raw), nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
