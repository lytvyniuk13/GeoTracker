package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"time"

	"geo-tracker/internal/domain"
	"geo-tracker/internal/repository"
	"geo-tracker/internal/transport/ws"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials = errors.New("невірний email або пароль")
	ErrForbidden          = errors.New("доступ до ресурсу заборонено")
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

// --- Management Service ---

type ManagementService struct {
	repo         *repository.ManagementRepo
	trackingRepo *repository.TrackingRepo
	wsHub        *ws.Hub
}

func NewManagementService(repo *repository.ManagementRepo, trackingRepo *repository.TrackingRepo, wsHub *ws.Hub) *ManagementService {
	return &ManagementService{repo: repo, trackingRepo: trackingRepo, wsHub: wsHub}
}

const tokenAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

func generateShortToken() (string, error) {
	const length = 6
	buf := make([]byte, length)
	max := big.NewInt(int64(len(tokenAlphabet)))
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		buf[i] = tokenAlphabet[n.Int64()]
	}
	return "TRK-" + string(buf), nil
}

func (s *ManagementService) CreateDevice(ctx context.Context, userID int, req domain.CreateDeviceReq) (*domain.DeviceWithDetails, error) {
	apiToken, err := generateShortToken()
	if err != nil {
		return nil, err
	}
	return s.repo.CreateDevice(ctx, userID, req.Name, req.DeviceType, req.IsThisDevice, req.ClientUID, apiToken)
}

func (s *ManagementService) ConnectDevice(ctx context.Context, userID int, req domain.ConnectDeviceReq) (*domain.DeviceWithDetails, error) {
	dev, err := s.repo.ConnectDeviceByToken(ctx, userID, req.APIToken, req.Name)
	if err != nil {
		return nil, err
	}
	// Повідомляємо власника пристрою в реальному часі, що до нього підключилися
	audienceIDs, _ := s.trackingRepo.GetDeviceAudienceUserIDs(ctx, dev.ID, userID)
	for _, uid := range audienceIDs {
		s.wsHub.BroadcastToUser(uid, domain.WSMessage{
			Type:       "device_connected",
			DeviceID:   dev.ID,
			DeviceName: dev.Name,
			RecordedAt: time.Now().UTC(),
		})
	}
	return dev, nil
}

func (s *ManagementService) ListDevices(ctx context.Context, userID int) ([]domain.DeviceWithDetails, error) {
	return s.repo.GetUserDevices(ctx, userID)
}

func (s *ManagementService) DeleteDevice(ctx context.Context, deviceID, userID int) error {
	return s.repo.DeleteDevice(ctx, deviceID, userID)
}

func (s *ManagementService) RenameDevice(ctx context.Context, deviceID, userID int, name string) error {
	return s.repo.RenameDevice(ctx, deviceID, userID, name)
}

// --- Routes ---

func (s *ManagementService) StartRouteRecording(ctx context.Context, userID, deviceID int) (*domain.Route, error) {
	ownerID, deviceName, ok, err := s.repo.CanAccessDevice(ctx, userID, deviceID)
	if err != nil || !ok {
		return nil, ErrForbidden
	}

	defaultName := fmt.Sprintf("Маршрут %s", time.Now().Format("02.01.2006 15:04"))
	route, created, err := s.repo.StartRoute(ctx, deviceID, defaultName)
	if err != nil {
		return nil, err
	}

	if created {
		now := time.Now().UTC()
		msg := fmt.Sprintf("%s почав запис маршруту", deviceName)
		audienceIDs, _ := s.trackingRepo.GetDeviceAudienceUserIDs(ctx, deviceID, ownerID)
		for _, uid := range audienceIDs {
			alertID, _ := s.trackingRepo.CreateAlert(ctx, uid, deviceID, nil, &route.ID, "ROUTE_STARTED", msg, now)
			s.wsHub.BroadcastToUser(uid, domain.WSMessage{
				Type:          "alert",
				DeviceID:      deviceID,
				DeviceName:    deviceName,
				ActiveRouteID: &route.ID,
				RecordedAt:    now,
				Alerts: []domain.AlertEvent{{
					ID:         alertID,
					DeviceID:   deviceID,
					DeviceName: deviceName,
					RouteID:    &route.ID,
					EventType:  "ROUTE_STARTED",
					Message:    msg,
					CreatedAt:  now,
				}},
			})
		}
	}

	return route, nil
}

func (s *ManagementService) StopRouteRecording(ctx context.Context, userID, deviceID int) (*domain.Route, error) {
	ownerID, deviceName, ok, err := s.repo.CanAccessDevice(ctx, userID, deviceID)
	if err != nil || !ok {
		return nil, ErrForbidden
	}

	route, err := s.repo.StopRoute(ctx, deviceID)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	msg := fmt.Sprintf("%s закінчив запис маршруту", deviceName)
	audienceIDs, _ := s.trackingRepo.GetDeviceAudienceUserIDs(ctx, deviceID, ownerID)
	for _, uid := range audienceIDs {
		alertID, _ := s.trackingRepo.CreateAlert(ctx, uid, deviceID, nil, &route.ID, "ROUTE_FINISHED", msg, now)
		s.wsHub.BroadcastToUser(uid, domain.WSMessage{
			Type:          "alert",
			DeviceID:      deviceID,
			DeviceName:    deviceName,
			ActiveRouteID: nil,
			RecordedAt:    now,
			Alerts: []domain.AlertEvent{{
				ID:         alertID,
				DeviceID:   deviceID,
				DeviceName: deviceName,
				RouteID:    &route.ID,
				EventType:  "ROUTE_FINISHED",
				Message:    msg,
				CreatedAt:  now,
			}},
		})
	}

	return route, nil
}

func (s *ManagementService) ListDeviceRoutes(ctx context.Context, userID, deviceID int) ([]domain.Route, error) {
	_, _, ok, err := s.repo.CanAccessDevice(ctx, userID, deviceID)
	if err != nil || !ok {
		return nil, ErrForbidden
	}
	return s.repo.GetDeviceRoutes(ctx, deviceID)
}

func (s *ManagementService) GetRouteDetails(ctx context.Context, userID, routeID int) (*domain.RouteDetailsResponse, error) {
	return s.repo.GetRouteDetails(ctx, routeID, userID)
}

func (s *ManagementService) RenameRoute(ctx context.Context, userID, routeID int, name string) error {
	return s.repo.RenameRoute(ctx, routeID, userID, name)
}

func (s *ManagementService) DeleteRoute(ctx context.Context, userID, routeID int) error {
	return s.repo.DeleteRoute(ctx, routeID, userID)
}

// --- Geofences & Alerts ---

func (s *ManagementService) CreateGeofence(ctx context.Context, userID int, req domain.CreateGeofenceReq) (*domain.Geofence, error) {
	return s.repo.CreateGeofence(ctx, userID, req.Name, req.Color, req.Coordinates)
}

func (s *ManagementService) UpdateGeofence(ctx context.Context, userID, geofenceID int, req domain.UpdateGeofenceReq) (*domain.Geofence, error) {
	return s.repo.UpdateGeofence(ctx, geofenceID, userID, req.Name, req.Color, req.Coordinates)
}

func (s *ManagementService) DeleteGeofence(ctx context.Context, userID, geofenceID int) error {
	return s.repo.DeleteGeofence(ctx, geofenceID, userID)
}

func (s *ManagementService) ListGeofences(ctx context.Context, userID int) ([]domain.Geofence, error) {
	return s.repo.GetUserGeofences(ctx, userID)
}

func (s *ManagementService) ListAlerts(ctx context.Context, userID int, deviceID *int) ([]domain.AlertEvent, error) {
	return s.repo.GetUserAlerts(ctx, userID, deviceID, 50)
}
