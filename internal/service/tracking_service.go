package service

import (
	"context"
	"errors"
	"fmt"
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
	if req.Accuracy != nil && *req.Accuracy > 500 {
		return ErrLowAccuracy
	}

	recordedAt := time.Now().UTC()
	if req.RecordedAt != nil {
		recordedAt = req.RecordedAt.UTC()
	}

	prevLon, prevLat, hasPrev, _ := s.repo.GetLastCoordinates(ctx, device.ID)

	activeRouteID, err := s.repo.SaveLocation(ctx, device.ID, req, recordedAt)
	if err != nil {
		return err
	}

	audienceIDs, _ := s.repo.GetDeviceAudienceUserIDs(ctx, device.ID, device.UserID)

	for _, uid := range audienceIDs {
		currZones, err := s.repo.GetMatchingGeofences(ctx, uid, req.Longitude, req.Latitude)
		if err != nil {
			continue
		}

		prevZones := make(map[int]string)
		if hasPrev {
			prevZones, _ = s.repo.GetMatchingGeofences(ctx, uid, prevLon, prevLat)
		}

		var alerts []domain.AlertEvent

		for zoneID, zoneName := range currZones {
			if _, wasInside := prevZones[zoneID]; !wasInside {
				zID := zoneID
				zName := zoneName
				msg := fmt.Sprintf("%s увійшов у '%s'", device.Name, zoneName)
				alertID, _ := s.repo.CreateAlert(ctx, uid, device.ID, &zID, activeRouteID, "ENTER", msg, recordedAt)
				alerts = append(alerts, domain.AlertEvent{
					ID:           alertID,
					DeviceID:     device.ID,
					DeviceName:   device.Name,
					GeofenceID:   &zID,
					GeofenceName: &zName,
					RouteID:      activeRouteID,
					EventType:    "ENTER",
					Message:      msg,
					CreatedAt:    recordedAt,
				})
			}
		}

		for zoneID, zoneName := range prevZones {
			if _, stillInside := currZones[zoneID]; !stillInside {
				zID := zoneID
				zName := zoneName
				msg := fmt.Sprintf("%s покинув '%s'", device.Name, zoneName)
				alertID, _ := s.repo.CreateAlert(ctx, uid, device.ID, &zID, activeRouteID, "EXIT", msg, recordedAt)
				alerts = append(alerts, domain.AlertEvent{
					ID:           alertID,
					DeviceID:     device.ID,
					DeviceName:   device.Name,
					GeofenceID:   &zID,
					GeofenceName: &zName,
					RouteID:      activeRouteID,
					EventType:    "EXIT",
					Message:      msg,
					CreatedAt:    recordedAt,
				})
			}
		}

		s.wsHub.BroadcastToUser(uid, domain.WSMessage{
			Type:          "location_update",
			DeviceID:      device.ID,
			DeviceName:    device.Name,
			Latitude:      req.Latitude,
			Longitude:     req.Longitude,
			Speed:         req.Speed,
			Accuracy:      req.Accuracy,
			BatteryLevel:  req.BatteryLevel,
			ActiveRouteID: activeRouteID,
			RecordedAt:    recordedAt,
			Alerts:        alerts,
		})
	}

	return nil
}
