package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"geo-tracker/internal/domain"
	"geo-tracker/internal/repository"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrForbidden          = errors.New("access denied to this resource")
)

type AuthService struct {
	repo      *repository.ManagementRepo
	jwtSecret []byte
}

func NewAuthService(repo *repository.ManagementRepo, secret string) *AuthService {
	return &AuthService{repo: repo, jwtSecret: []byte(secret)}
}

func (s *AuthService) Register(ctx context.Context, req domain.RegisterReq) (*domain.AuthResponse, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	user, err := s.repo.CreateUser(ctx, req.Email, string(hash), req.FullName)
	if err != nil {
		return nil, err
	}

	token, err := s.generateJWT(user.ID)
	if err != nil {
		return nil, err
	}

	return &domain.AuthResponse{Token: token, User: *user}, nil
}

func (s *AuthService) Login(ctx context.Context, req domain.LoginReq) (*domain.AuthResponse, error) {
	user, err := s.repo.GetUserByEmail(ctx, req.Email)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		return nil, ErrInvalidCredentials
	}

	token, err := s.generateJWT(user.ID)
	if err != nil {
		return nil, err
	}

	return &domain.AuthResponse{Token: token, User: *user}, nil
}

func (s *AuthService) ParseToken(tokenString string) (int, error) {
	token, err := jwt.Parse(tokenString, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return s.jwtSecret, nil
	})
	if err != nil || !token.Valid {
		return 0, errors.New("invalid token")
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return 0, errors.New("invalid claims")
	}

	userIDFloat, ok := claims["sub"].(float64)
	if !ok {
		return 0, errors.New("missing subject claim")
	}
	return int(userIDFloat), nil
}

func (s *AuthService) generateJWT(userID int) (string, error) {
	claims := jwt.MapClaims{
		"sub": userID,
		"exp": time.Now().Add(72 * time.Hour).Unix(),
		"iat": time.Now().Unix(),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.jwtSecret)
}

// --- Device & Geofence Service ---

type ManagementService struct {
	repo *repository.ManagementRepo
}

func NewManagementService(repo *repository.ManagementRepo) *ManagementService {
	return &ManagementService{repo: repo}
}

func (s *ManagementService) CreateDevice(ctx context.Context, userID int, req domain.CreateDeviceReq) (*domain.DeviceWithToken, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	apiToken := "trk_" + hex.EncodeToString(raw)

	return s.repo.CreateDevice(ctx, userID, req.Name, req.DeviceType, apiToken)
}

func (s *ManagementService) ListDevices(ctx context.Context, userID int) ([]domain.DeviceWithToken, error) {
	return s.repo.GetUserDevices(ctx, userID)
}

func (s *ManagementService) DeleteDevice(ctx context.Context, deviceID, userID int) error {
	return s.repo.DeleteDevice(ctx, deviceID, userID)
}

func (s *ManagementService) CreateGeofence(ctx context.Context, userID int, req domain.CreateGeofenceReq) (*domain.Geofence, error) {
	return s.repo.CreateGeofence(ctx, userID, req.Name, req.Coordinates)
}

func (s *ManagementService) ListGeofences(ctx context.Context, userID int) ([]domain.Geofence, error) {
	return s.repo.GetUserGeofences(ctx, userID)
}

func (s *ManagementService) ListAlerts(ctx context.Context, userID int) ([]domain.AlertRecord, error) {
	return s.repo.GetUserAlerts(ctx, userID, 50)
}

func (s *ManagementService) GetDeviceHistory(ctx context.Context, userID, deviceID int, from, to time.Time) (*domain.RouteHistoryResponse, error) {
	allowed, err := s.repo.DeviceBelongsToUser(ctx, deviceID, userID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrForbidden
	}

	points, distance, err := s.repo.GetRouteHistory(ctx, deviceID, from, to)
	if err != nil {
		return nil, err
	}

	return &domain.RouteHistoryResponse{
		DeviceID:            deviceID,
		From:                from,
		To:                  to,
		TotalDistanceMeters: distance,
		PointsCount:         len(points),
		Points:              points,
	}, nil
}