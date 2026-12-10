package repository

import (
	"context"
	"strings"
	"time"

	"geo-tracker/internal/domain"

	"github.com/jackc/pgx/v5/pgxpool"
)

type TrackingRepo struct {
	db *pgxpool.Pool
}

func NewTrackingRepo(db *pgxpool.Pool) *TrackingRepo {
	return &TrackingRepo{db: db}
}

func (r *TrackingRepo) GetDeviceByToken(ctx context.Context, token string) (*domain.Device, error) {
	normalized := strings.ToUpper(strings.TrimSpace(token))
	query := `
		SELECT d.id, d.user_id, d.name, d.device_type, d.is_this_device, d.api_token, d.is_active,
		       (SELECT id FROM routes WHERE device_id = d.id AND status = 'recording' LIMIT 1) AS active_route_id
		FROM devices d
		WHERE UPPER(d.api_token) = $1 AND d.is_active = TRUE`

	var d domain.Device
	err := r.db.QueryRow(ctx, query, normalized).Scan(
		&d.ID, &d.UserID, &d.Name, &d.DeviceType, &d.IsThisDevice, &d.APIToken, &d.IsActive, &d.ActiveRouteID,
	)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// GetDeviceAudienceUserIDs повертає ID власника пристрою та всіх користувачів, які підключилися до нього
func (r *TrackingRepo) GetDeviceAudienceUserIDs(ctx context.Context, deviceID, ownerID int) ([]int, error) {
	rows, err := r.db.Query(ctx, `SELECT watcher_id FROM device_connections WHERE device_id = $1`, deviceID)
	if err != nil {
		return []int{ownerID}, nil
	}
	defer rows.Close()

	seen := map[int]bool{ownerID: true}
	ids := []int{ownerID}
	for rows.Next() {
		var wID int
		if err := rows.Scan(&wID); err == nil && !seen[wID] {
			seen[wID] = true
			ids = append(ids, wID)
		}
	}
	return ids, nil
}

func (r *TrackingRepo) SaveLocation(ctx context.Context, deviceID int, req domain.IncomingLocationReq, recordedAt time.Time) (*int, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var activeRouteID *int
	_ = tx.QueryRow(ctx, `SELECT id FROM routes WHERE device_id = $1 AND status = 'recording' LIMIT 1`, deviceID).Scan(&activeRouteID)

	insertQuery := `
		INSERT INTO locations (device_id, route_id, geom, speed, accuracy, battery_level, recorded_at)
		VALUES ($1, $2, ST_SetSRID(ST_MakePoint($3, $4), 4326)::geography, $5, $6, $7, $8)`

	_, err = tx.Exec(ctx, insertQuery,
		deviceID, activeRouteID, req.Longitude, req.Latitude, req.Speed, req.Accuracy, req.BatteryLevel, recordedAt,
	)
	if err != nil {
		return nil, err
	}

	_, err = tx.Exec(ctx, `UPDATE devices SET last_seen_at = $1 WHERE id = $2`, recordedAt, deviceID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return activeRouteID, nil
}

func (r *TrackingRepo) GetMatchingGeofences(ctx context.Context, userID int, lon, lat float64) (map[int]string, error) {
	query := `
		SELECT id, name
		FROM geofences
		WHERE user_id = $1
		  AND is_active = TRUE
		  AND ST_Intersects(area, ST_SetSRID(ST_MakePoint($2, $3), 4326)::geography)`

	rows, err := r.db.Query(ctx, query, userID, lon, lat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	zones := make(map[int]string)
	for rows.Next() {
		var id int
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		zones[id] = name
	}
	return zones, rows.Err()
}

func (r *TrackingRepo) GetLastCoordinates(ctx context.Context, deviceID int) (lon, lat float64, found bool, err error) {
	query := `
		SELECT ST_X(geom::geometry), ST_Y(geom::geometry)
		FROM locations
		WHERE device_id = $1
		ORDER BY recorded_at DESC
		LIMIT 1`

	err = r.db.QueryRow(ctx, query, deviceID).Scan(&lon, &lat)
	if err != nil {
		return 0, 0, false, nil
	}
	return lon, lat, true, nil
}

func (r *TrackingRepo) CreateAlert(ctx context.Context, userID, deviceID int, geofenceID, routeID *int, eventType, message string, createdAt time.Time) (int64, error) {
	query := `
		INSERT INTO alerts (user_id, device_id, geofence_id, route_id, event_type, message, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id`

	var id int64
	err := r.db.QueryRow(ctx, query, userID, deviceID, geofenceID, routeID, eventType, message, createdAt).Scan(&id)
	return id, err
}
