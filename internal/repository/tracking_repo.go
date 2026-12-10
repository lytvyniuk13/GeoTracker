package repository

import (
	"context"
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

// GetDeviceByToken шукає активний пристрій за його API-ключем
func (r *TrackingRepo) GetDeviceByToken(ctx context.Context, token string) (*domain.Device, error) {
	query := `
		SELECT id, user_id, name, device_type, is_active
		FROM devices
		WHERE api_token = $1 AND is_active = TRUE`

	var d domain.Device
	err := r.db.QueryRow(ctx, query, token).Scan(&d.ID, &d.UserID, &d.Name, &d.DeviceType, &d.IsActive)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// SaveLocation записує координату як GEOGRAPHY(Point, 4326) та оновлює час останньої активності
func (r *TrackingRepo) SaveLocation(ctx context.Context, deviceID int, req domain.IncomingLocationReq, recordedAt time.Time) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	insertQuery := `
		INSERT INTO locations (device_id, geom, speed, accuracy, battery_level, recorded_at)
		VALUES ($1, ST_SetSRID(ST_MakePoint($2, $3), 4326)::geography, $4, $5, $6, $7)`

	_, err = tx.Exec(ctx, insertQuery,
		deviceID, req.Longitude, req.Latitude, req.Speed, req.Accuracy, req.BatteryLevel, recordedAt,
	)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `UPDATE devices SET last_seen_at = $1 WHERE id = $2`, recordedAt, deviceID)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// GetMatchingGeofences повертає словник [geofence_id] -> name усіх активних геозон користувача,
// у які потрапляє задана координата (використовує GiST-індекс таблиці geofences)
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

// GetLastCoordinates повертає попередню збережену точку пристрою (для фіксації входу/виходу із зони)
func (r *TrackingRepo) GetLastCoordinates(ctx context.Context, deviceID int) (lon, lat float64, found bool, err error) {
	query := `
		SELECT ST_X(geom::geometry), ST_Y(geom::geometry)
		FROM locations
		WHERE device_id = $1
		ORDER BY recorded_at DESC
		LIMIT 1`

	err = r.db.QueryRow(ctx, query, deviceID).Scan(&lon, &lat)
	if err != nil {
		return 0, 0, false, nil // Якщо точок ще не було, це не помилка
	}
	return lon, lat, true, nil
}

// SaveGeofenceAlert зберігає подію перетину геозони в БД
func (r *TrackingRepo) SaveGeofenceAlert(ctx context.Context, deviceID, geofenceID int, eventType string, createdAt time.Time) error {
	query := `
		INSERT INTO geofence_alerts (device_id, geofence_id, event_type, created_at)
		VALUES ($1, $2, $3, $4)`
	_, err := r.db.Exec(ctx, query, deviceID, geofenceID, eventType, createdAt)
	return err
}