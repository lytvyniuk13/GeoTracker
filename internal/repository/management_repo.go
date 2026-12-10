package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"geo-tracker/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ManagementRepo struct {
	db *pgxpool.Pool
}

func NewManagementRepo(db *pgxpool.Pool) *ManagementRepo {
	return &ManagementRepo{db: db}
}

// --- Users ---

func (r *ManagementRepo) CreateUser(ctx context.Context, email, passwordHash, fullName string) (*domain.User, error) {
	query := `
		INSERT INTO users (email, password_hash, full_name)
		VALUES ($1, $2, $3)
		RETURNING id, email, full_name, created_at`

	var u domain.User
	err := r.db.QueryRow(ctx, query, email, passwordHash, fullName).Scan(
		&u.ID, &u.Email, &u.FullName, &u.CreatedAt,
	)
	return &u, err
}

func (r *ManagementRepo) GetUserByEmail(ctx context.Context, email string) (*domain.User, error) {
	query := `SELECT id, email, password_hash, full_name, created_at FROM users WHERE email = $1`
	var u domain.User
	err := r.db.QueryRow(ctx, query, email).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.FullName, &u.CreatedAt,
	)
	return &u, err
}

// --- Devices ---

func (r *ManagementRepo) CreateDevice(ctx context.Context, userID int, name, deviceType, apiToken string) (*domain.DeviceWithToken, error) {
	query := `
		INSERT INTO devices (user_id, name, device_type, api_token)
		VALUES ($1, $2, $3, $4)
		RETURNING id, name, device_type, api_token, is_active, last_seen_at, created_at`

	var d domain.DeviceWithToken
	err := r.db.QueryRow(ctx, query, userID, name, deviceType, apiToken).Scan(
		&d.ID, &d.Name, &d.DeviceType, &d.APIToken, &d.IsActive, &d.LastSeenAt, &d.CreatedAt,
	)
	return &d, err
}

func (r *ManagementRepo) GetUserDevices(ctx context.Context, userID int) ([]domain.DeviceWithToken, error) {
	query := `
		SELECT id, name, device_type, api_token, is_active, last_seen_at, created_at
		FROM devices
		WHERE user_id = $1
		ORDER BY created_at DESC`

	rows, err := r.db.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	devices := make([]domain.DeviceWithToken, 0)
	for rows.Next() {
		var d domain.DeviceWithToken
		if err := rows.Scan(&d.ID, &d.Name, &d.DeviceType, &d.APIToken, &d.IsActive, &d.LastSeenAt, &d.CreatedAt); err != nil {
			return nil, err
		}
		devices = append(devices, d)
	}
	return devices, rows.Err()
}

func (r *ManagementRepo) DeviceBelongsToUser(ctx context.Context, deviceID, userID int) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM devices WHERE id = $1 AND user_id = $2)`, deviceID, userID).Scan(&exists)
	return exists, err
}

func (r *ManagementRepo) DeleteDevice(ctx context.Context, deviceID, userID int) error {
	_, err := r.db.Exec(ctx, `DELETE FROM devices WHERE id = $1 AND user_id = $2`, deviceID, userID)
	return err
}

// --- Geofences & Alerts ---

// CreateGeofence приймає масив координат [lat, lon], формує замкнений WKT-полігон і зберігає у PostGIS
func (r *ManagementRepo) CreateGeofence(ctx context.Context, userID int, name string, coords [][]float64) (*domain.Geofence, error) {
	// Формуємо рядок вигляду "lon1 lat1, lon2 lat2, ..., lon1 lat1"
	pairs := make([]string, 0, len(coords)+1)
	for _, pt := range coords {
		pairs = append(pairs, fmt.Sprintf("%f %f", pt[1], pt[0])) // У PostGIS: спочатку Lon, потім Lat
	}
	// PostGIS вимагає, щоб перша і остання точки полігону збігалися
	if coords[0][0] != coords[len(coords)-1][0] || coords[0][1] != coords[len(coords)-1][1] {
		pairs = append(pairs, fmt.Sprintf("%f %f", coords[0][1], coords[0][0]))
	}
	wktPolygon := fmt.Sprintf("POLYGON((%s))", strings.Join(pairs, ", "))

	query := `
		INSERT INTO geofences (user_id, name, area)
		VALUES ($1, $2, ST_GeogFromText($3))
		RETURNING id, user_id, name, ST_AsGeoJSON(area)::jsonb, is_active, created_at`

	var g domain.Geofence
	err := r.db.QueryRow(ctx, query, userID, name, wktPolygon).Scan(
		&g.ID, &g.UserID, &g.Name, &g.GeoJSON, &g.IsActive, &g.CreatedAt,
	)
	return &g, err
}

func (r *ManagementRepo) GetUserGeofences(ctx context.Context, userID int) ([]domain.Geofence, error) {
	query := `
		SELECT id, user_id, name, ST_AsGeoJSON(area)::jsonb, is_active, created_at
		FROM geofences
		WHERE user_id = $1 AND is_active = TRUE
		ORDER BY created_at DESC`

	rows, err := r.db.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	zones := make([]domain.Geofence, 0)
	for rows.Next() {
		var g domain.Geofence
		if err := rows.Scan(&g.ID, &g.UserID, &g.Name, &g.GeoJSON, &g.IsActive, &g.CreatedAt); err != nil {
			return nil, err
		}
		zones = append(zones, g)
	}
	return zones, rows.Err()
}

func (r *ManagementRepo) GetUserAlerts(ctx context.Context, userID int, limit int) ([]domain.AlertRecord, error) {
	query := `
		SELECT a.id, a.device_id, d.name, a.geofence_id, g.name, a.event_type, a.created_at
		FROM geofence_alerts a
		JOIN devices d ON d.id = a.device_id
		JOIN geofences g ON g.id = a.geofence_id
		WHERE d.user_id = $1
		ORDER BY a.created_at DESC
		LIMIT $2`

	rows, err := r.db.Query(ctx, query, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	alerts := make([]domain.AlertRecord, 0)
	for rows.Next() {
		var item domain.AlertRecord
		if err := rows.Scan(
			&item.ID, &item.DeviceID, &item.DeviceName,
			&item.GeofenceID, &item.GeofenceName, &item.EventType, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		alerts = append(alerts, item)
	}
	return alerts, rows.Err()
}

// --- Route History & PostGIS Distance ---

func (r *ManagementRepo) GetRouteHistory(ctx context.Context, deviceID int, from, to time.Time) ([]domain.HistoryPoint, float64, error) {
	pointsQuery := `
		SELECT ST_Y(geom::geometry), ST_X(geom::geometry), speed, recorded_at
		FROM locations
		WHERE device_id = $1 AND recorded_at BETWEEN $2 AND $3
		ORDER BY recorded_at ASC`

	rows, err := r.db.Query(ctx, pointsQuery, deviceID, from, to)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	points := make([]domain.HistoryPoint, 0)
	for rows.Next() {
		var p domain.HistoryPoint
		if err := rows.Scan(&p.Latitude, &p.Longitude, &p.Speed, &p.RecordedAt); err != nil {
			return nil, 0, err
		}
		points = append(points, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	// Розрахунок повної геодезичної дистанції маршруту в метрах засобами PostGIS
	distQuery := `
		SELECT COALESCE(
			ST_Length(ST_MakeLine(geom::geometry ORDER BY recorded_at ASC)::geography),
			0
		)
		FROM locations
		WHERE device_id = $1 AND recorded_at BETWEEN $2 AND $3`

	var distanceMeters float64
	if err := r.db.QueryRow(ctx, distQuery, deviceID, from, to).Scan(&distanceMeters); err != nil {
		return nil, 0, err
	}

	return points, distanceMeters, nil
}