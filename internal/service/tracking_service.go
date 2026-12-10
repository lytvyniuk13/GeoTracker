package service

import (
	"context"
	"errors"
	"time"

	"geo-tracker/internal/domain"
	"geo-tracker/internal/repository"
	"geo-tracker/internal/transport/ws"
)

var ErrLowAccuracy = errors.New("coordinate accuracy exceeds threshold")

type TrackingService struct {
	repo  *repository.TrackingRepo
	wsHub *ws.Hub
}

func NewTrackingService(repo *repository.TrackingRepo, wsHub *ws.Hub) *TrackingService {
	return &TrackingService{repo: repo, wsHub: wsHub}
}

func (s *TrackingService) AuthenticateDevice(ctx context.Context, token string) (*domain.Device, error) {
	return s.repo.GetDeviceByToken(ctx, token)
}

func (s *TrackingService) ProcessLocation(ctx context.Context, device *domain.Device, req domain.IncomingLocationReq) error {
	// Фільтрація грубого шуму (опціонально)
	if req.Accuracy != nil && *req.Accuracy > 500 {
		return ErrLowAccuracy
	}

	recordedAt := time.Now().UTC()
	if req.RecordedAt != nil {
		recordedAt = req.RecordedAt.UTC()
	}

	// 1. Отримуємо попередню точку для визначення переходу між геозонами
	prevLon, prevLat, hasPrev, _ := s.repo.GetLastCoordinates(ctx, device.ID)

	// 2. Зберігаємо нову точку в PostgreSQL
	if err := s.repo.SaveLocation(ctx, device.ID, req, recordedAt); err != nil {
		return err
	}

	// 3. Перевіряємо геозони для поточної та попередньої координат
	currZones, err := s.repo.GetMatchingGeofences(ctx, device.UserID, req.Longitude, req.Latitude)
	if err != nil {
		return err
	}

	prevZones := make(map[int]string)
	if hasPrev {
		prevZones, _ = s.repo.GetMatchingGeofences(ctx, device.UserID, prevLon, prevLat)
	}

	var alerts []domain.GeofenceAlertEvent

	// Перевірка входу (ENTER): є в поточних, не було в попередніх
	for zoneID, zoneName := range currZones {
		if _, wasInside := prevZones[zoneID]; !wasInside {
			_ = s.repo.SaveGeofenceAlert(ctx, device.ID, zoneID, "ENTER", recordedAt)
			alerts = append(alerts, domain.GeofenceAlertEvent{
				GeofenceID:   zoneID,
				GeofenceName: zoneName,
				EventType:    "ENTER",
				CreatedAt:    recordedAt,
			})
		}
	}

	// Перевірка виходу (EXIT): було в попередніх, немає в поточних
	for zoneID, zoneName := range prevZones {
		if _, stillInside := currZones[zoneID]; !stillInside {
			_ = s.repo.SaveGeofenceAlert(ctx, device.ID, zoneID, "EXIT", recordedAt)
			alerts = append(alerts, domain.GeofenceAlertEvent{
				GeofenceID:   zoneID,
				GeofenceName: zoneName,
				EventType:    "EXIT",
				CreatedAt:    recordedAt,
			})
		}
	}

	// 4. Миттєво пушимо оновлення на карту власника пристрою через WebSocket
	s.wsHub.BroadcastToUser(device.UserID, domain.WSMessage{
		Type:         "location_update",
		DeviceID:     device.ID,
		DeviceName:   device.Name,
		Latitude:     req.Latitude,
		Longitude:    req.Longitude,
		Speed:        req.Speed,
		BatteryLevel: req.BatteryLevel,
		RecordedAt:   recordedAt,
		Alerts:       alerts,
	})

	return nil
}