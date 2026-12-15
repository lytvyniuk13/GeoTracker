package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"geo-tracker/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound            = errors.New("сутність не знайдено")
	ErrTokenNotFound       = errors.New("пристрій із таким токеном не знайдено")
	ErrDeviceAlreadyExists = errors.New("цей фізичний пристрій вже зареєстровано на вашому акаунті")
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

// --- Devices & Connections ---

func (r *ManagementRepo) CreateDevice(ctx context.Context, userID int, name, deviceType string, isThisDevice bool, clientUID, apiToken string) (*domain.DeviceWithDetails, error) {
	var clientUIDPtr *string
	if trimmed := strings.TrimSpace(clientUID); trimmed != "" {
		clientUIDPtr = &trimmed
	}

	query := `
		INSERT INTO devices (user_id, name, device_type, is_this_device, client_uid, api_token)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, name, device_type, is_this_device, client_uid, api_token, is_active, last_seen_at, created_at`

	var d domain.DeviceWithDetails
	err := r.db.QueryRow(ctx, query, userID, name, deviceType, isThisDevice, clientUIDPtr, apiToken).Scan(
		&d.ID, &d.Name, &d.DeviceType, &d.IsThisDevice, &d.ClientUID, &d.APIToken, &d.IsActive, &d.LastSeenAt, &d.CreatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrDeviceAlreadyExists
		}
		return nil, err
	}
	return &d, nil
}

// ConnectDeviceByToken підключає існуючий пристрій за його токеном до поточного акаунта
func (r *ManagementRepo) ConnectDeviceByToken(ctx context.Context, watcherID int, apiToken, customName string) (*domain.DeviceWithDetails, error) {
	normalized := strings.ToUpper(strings.TrimSpace(apiToken))
	cleanName := strings.TrimSpace(customName)

	var d domain.DeviceWithDetails
	var ownerID int
	err := r.db.QueryRow(ctx, `
		SELECT id, user_id, name, device_type, is_this_device, api_token, is_active, last_seen_at, created_at
		FROM devices
		WHERE UPPER(api_token) = $1 AND is_active = TRUE`, normalized,
	).Scan(
		&d.ID, &ownerID, &d.Name, &d.DeviceType, &d.IsThisDevice, &d.APIToken, &d.IsActive, &d.LastSeenAt, &d.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrTokenNotFound
		}
		return nil, err
	}

	if ownerID != watcherID {
		_, err = r.db.Exec(ctx, `
			INSERT INTO device_connections (watcher_id, device_id, custom_name)
			VALUES ($1, $2, NULLIF($3, ''))
			ON CONFLICT (watcher_id, device_id)
			DO UPDATE SET custom_name = COALESCE(NULLIF($3, ''), device_connections.custom_name)`,
			watcherID, d.ID, cleanName,
		)
		if err != nil {
			return nil, err
		}
		d.IsConnected = true
		d.IsThisDevice = false
		if cleanName != "" {
			d.Name = cleanName
		}
	} else if cleanName != "" {
		_, _ = r.db.Exec(ctx, `UPDATE devices SET name = $1 WHERE id = $2`, cleanName, d.ID)
		d.Name = cleanName
	}

	return &d, nil
}

func (r *ManagementRepo) GetUserDevices(ctx context.Context, userID int) ([]domain.DeviceWithDetails, error) {
	query := `
		SELECT
			d.id,
			d.name,
			d.device_type,
			d.is_this_device,
			FALSE AS is_connected,
			d.client_uid,
			COALESCE(
				(SELECT array_agg(u.full_name || ' (' || u.email || ')')
				 FROM device_connections dc
				 JOIN users u ON u.id = dc.watcher_id
				 WHERE dc.device_id = d.id),
				'{}'::text[]
			) AS watchers,
			d.api_token,
			d.is_active,
			d.last_seen_at,
			d.created_at,
			l.lat, l.lon, l.speed, l.battery_level,
			(SELECT id FROM routes WHERE device_id = d.id AND status = 'recording' LIMIT 1) AS active_route_id
		FROM devices d
		LEFT JOIN LATERAL (
			SELECT ST_Y(geom::geometry) AS lat, ST_X(geom::geometry) AS lon, speed, battery_level
			FROM locations
			WHERE device_id = d.id
			ORDER BY recorded_at DESC
			LIMIT 1
		) l ON TRUE
		WHERE d.user_id = $1

		UNION ALL

		SELECT
			d.id,
			COALESCE(NULLIF(dc.custom_name, ''), d.name) AS name,
			d.device_type,
			FALSE AS is_this_device,
			TRUE AS is_connected,
			NULL::varchar AS client_uid,
			'{}'::text[] AS watchers,
			d.api_token,
			d.is_active,
			d.last_seen_at,
			dc.created_at,
			l.lat, l.lon, l.speed, l.battery_level,
			(SELECT id FROM routes WHERE device_id = d.id AND status = 'recording' LIMIT 1) AS active_route_id
		FROM device_connections dc
		JOIN devices d ON d.id = dc.device_id
		LEFT JOIN LATERAL (
			SELECT ST_Y(geom::geometry) AS lat, ST_X(geom::geometry) AS lon, speed, battery_level
			FROM locations
			WHERE device_id = d.id
			ORDER BY recorded_at DESC
			LIMIT 1
		) l ON TRUE
		WHERE dc.watcher_id = $1

		ORDER BY is_this_device DESC, created_at DESC`

	rows, err := r.db.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	devices := make([]domain.DeviceWithDetails, 0)
	for rows.Next() {
		var d domain.DeviceWithDetails
		if err := rows.Scan(
			&d.ID, &d.Name, &d.DeviceType, &d.IsThisDevice, &d.IsConnected, &d.ClientUID, &d.Watchers,
			&d.APIToken, &d.IsActive, &d.LastSeenAt, &d.CreatedAt,
			&d.LastLatitude, &d.LastLongitude, &d.LastSpeed, &d.LastBattery, &d.ActiveRouteID,
		); err != nil {
			return nil, err
		}
		devices = append(devices, d)
	}
	return devices, rows.Err()
}

// CanAccessDevice перевіряє, чи є користувач власником або підключеним спостерігачем пристрою
func (r *ManagementRepo) CanAccessDevice(ctx context.Context, userID, deviceID int) (ownerID int, displayName string, hasAccess bool, err error) {
	query := `
		SELECT d.user_id, COALESCE(NULLIF(dc.custom_name, ''), d.name)
		FROM devices d
		LEFT JOIN device_connections dc ON dc.device_id = d.id AND dc.watcher_id = $1
		WHERE d.id = $2 AND (d.user_id = $1 OR dc.watcher_id IS NOT NULL)`

	err = r.db.QueryRow(ctx, query, userID, deviceID).Scan(&ownerID, &displayName)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "", false, nil
		}
		return 0, "", false, err
	}
	return ownerID, displayName, true, nil
}

// DeleteDevice видаляє власний пристрій або від'єднує підключений пристрій
func (r *ManagementRepo) DeleteDevice(ctx context.Context, deviceID, userID int) error {
	res, err := r.db.Exec(ctx, `DELETE FROM devices WHERE id = $1 AND user_id = $2`, deviceID, userID)
	if err != nil {
		return err
	}
	if res.RowsAffected() > 0 {
		return nil
	}

	resConn, err := r.db.Exec(ctx, `DELETE FROM device_connections WHERE device_id = $1 AND watcher_id = $2`, deviceID, userID)
	if err != nil {
		return err
	}
	if resConn.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// RenameDevice змінює назву власного пристрою або власне ім'я підключеного пристрою
func (r *ManagementRepo) RenameDevice(ctx context.Context, deviceID, userID int, newName string) error {
	cleanName := strings.TrimSpace(newName)
	res, err := r.db.Exec(ctx, `UPDATE devices SET name = $1 WHERE id = $2 AND user_id = $3`, cleanName, deviceID, userID)
	if err != nil {
		return err
	}
	if res.RowsAffected() > 0 {
		return nil
	}

	resConn, err := r.db.Exec(ctx, `UPDATE device_connections SET custom_name = $1 WHERE device_id = $2 AND watcher_id = $3`, cleanName, deviceID, userID)
	if err != nil {
		return err
	}
	if resConn.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Routes ---

func (r *ManagementRepo) StartRoute(ctx context.Context, deviceID int, routeName string) (*domain.Route, bool, error) {
	var existing domain.Route
	err := r.db.QueryRow(ctx, `
		SELECT id, device_id, name, status, started_at, ended_at, distance_meters, avg_speed
		FROM routes
		WHERE device_id = $1 AND status = 'recording'
		LIMIT 1`, deviceID).Scan(
		&existing.ID, &existing.DeviceID, &existing.Name, &existing.Status,
		&existing.StartedAt, &existing.EndedAt, &existing.DistanceMeters, &existing.AvgSpeed,
	)
	if err == nil {
		return &existing, false, nil
	}

	var created domain.Route
	err = r.db.QueryRow(ctx, `
		INSERT INTO routes (device_id, name, status, started_at)
		VALUES ($1, $2, 'recording', NOW())
		RETURNING id, device_id, name, status, started_at, ended_at, distance_meters, avg_speed`,
		deviceID, routeName,
	).Scan(
		&created.ID, &created.DeviceID, &created.Name, &created.Status,
		&created.StartedAt, &created.EndedAt, &created.DistanceMeters, &created.AvgSpeed,
	)
	return &created, true, err
}

func (r *ManagementRepo) StopRoute(ctx context.Context, deviceID int) (*domain.Route, error) {
	var route domain.Route
	err := r.db.QueryRow(ctx, `
		SELECT id, device_id, name, status, started_at
		FROM routes
		WHERE device_id = $1 AND status = 'recording'
		LIMIT 1`, deviceID).Scan(&route.ID, &route.DeviceID, &route.Name, &route.Status, &route.StartedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	var distanceMeters float64
	var avgPacketSpeed float32
	var pointsCount int
	err = r.db.QueryRow(ctx, `
		SELECT
			COALESCE(ST_Length(ST_MakeLine(geom::geometry ORDER BY recorded_at ASC)::geography), 0),
			COALESCE(AVG(speed), 0),
			COUNT(*)
		FROM locations
		WHERE route_id = $1`, route.ID).Scan(&distanceMeters, &avgPacketSpeed, &pointsCount)
	if err != nil {
		return nil, err
	}

	endedAt := time.Now().UTC()
	durationSec := endedAt.Sub(route.StartedAt).Seconds()
	avgSpeed := avgPacketSpeed
	if durationSec > 0 && distanceMeters > 0 {
		avgSpeed = float32(distanceMeters / durationSec)
	}

	err = r.db.QueryRow(ctx, `
		UPDATE routes
		SET status = 'completed', ended_at = $1, distance_meters = $2, avg_speed = $3
		WHERE id = $4
		RETURNING id, device_id, name, status, started_at, ended_at, distance_meters, avg_speed`,
		endedAt, distanceMeters, avgSpeed, route.ID,
	).Scan(
		&route.ID, &route.DeviceID, &route.Name, &route.Status,
		&route.StartedAt, &route.EndedAt, &route.DistanceMeters, &route.AvgSpeed,
	)
	route.PointsCount = pointsCount
	return &route, err
}

func (r *ManagementRepo) GetDeviceRoutes(ctx context.Context, deviceID int) ([]domain.Route, error) {
	query := `
		SELECT
			rt.id, rt.device_id, rt.name, rt.status, rt.started_at, rt.ended_at,
			CASE
				WHEN rt.status = 'recording' THEN COALESCE((SELECT ST_Length(ST_MakeLine(geom::geometry ORDER BY recorded_at ASC)::geography) FROM locations WHERE route_id = rt.id), 0)
				ELSE rt.distance_meters
			END AS distance_meters,
			CASE
				WHEN rt.status = 'recording' THEN COALESCE((SELECT AVG(speed) FROM locations WHERE route_id = rt.id), 0)
				ELSE rt.avg_speed
			END AS avg_speed,
			(SELECT COUNT(*) FROM locations WHERE route_id = rt.id) AS points_count
		FROM routes rt
		WHERE rt.device_id = $1
		ORDER BY rt.started_at DESC`

	rows, err := r.db.Query(ctx, query, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	routes := make([]domain.Route, 0)
	for rows.Next() {
		var rt domain.Route
		if err := rows.Scan(
			&rt.ID, &rt.DeviceID, &rt.Name, &rt.Status, &rt.StartedAt, &rt.EndedAt,
			&rt.DistanceMeters, &rt.AvgSpeed, &rt.PointsCount,
		); err != nil {
			return nil, err
		}
		routes = append(routes, rt)
	}
	return routes, rows.Err()
}

func (r *ManagementRepo) GetRouteDetails(ctx context.Context, routeID, userID int) (*domain.RouteDetailsResponse, error) {
	var rt domain.Route
	err := r.db.QueryRow(ctx, `
		SELECT rt.id, rt.device_id, rt.name, rt.status, rt.started_at, rt.ended_at, rt.distance_meters, rt.avg_speed
		FROM routes rt
		JOIN devices d ON d.id = rt.device_id
		LEFT JOIN device_connections dc ON dc.device_id = d.id AND dc.watcher_id = $2
		WHERE rt.id = $1 AND (d.user_id = $2 OR dc.watcher_id IS NOT NULL)`, routeID, userID).Scan(
		&rt.ID, &rt.DeviceID, &rt.Name, &rt.Status, &rt.StartedAt, &rt.EndedAt, &rt.DistanceMeters, &rt.AvgSpeed,
	)
	if err != nil {
		return nil, ErrNotFound
	}

	rows, err := r.db.Query(ctx, `
		SELECT id, ST_Y(geom::geometry), ST_X(geom::geometry), speed, accuracy, battery_level, recorded_at
		FROM locations
		WHERE route_id = $1
		ORDER BY recorded_at ASC`, routeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	points := make([]domain.RoutePoint, 0)
	for rows.Next() {
		var p domain.RoutePoint
		if err := rows.Scan(&p.ID, &p.Latitude, &p.Longitude, &p.Speed, &p.Accuracy, &p.BatteryLevel, &p.RecordedAt); err != nil {
			return nil, err
		}
		points = append(points, p)
	}
	rt.PointsCount = len(points)
	return &domain.RouteDetailsResponse{Route: rt, Points: points}, rows.Err()
}

func (r *ManagementRepo) RenameRoute(ctx context.Context, routeID, userID int, newName string) error {
	res, err := r.db.Exec(ctx, `
		UPDATE routes rt
		SET name = $1
		FROM devices d
		LEFT JOIN device_connections dc ON dc.device_id = d.id AND dc.watcher_id = $3
		WHERE rt.id = $2 AND rt.device_id = d.id AND (d.user_id = $3 OR dc.watcher_id IS NOT NULL)`,
		newName, routeID, userID,
	)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *ManagementRepo) DeleteRoute(ctx context.Context, routeID, userID int) error {
	res, err := r.db.Exec(ctx, `
		DELETE FROM routes rt
		USING devices d
		LEFT JOIN device_connections dc ON dc.device_id = d.id AND dc.watcher_id = $2
		WHERE rt.id = $1 AND rt.device_id = d.id AND (d.user_id = $2 OR dc.watcher_id IS NOT NULL)`,
		routeID, userID,
	)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Geofences ---

func buildWKTPolygon(coords [][]float64) string {
	pairs := make([]string, 0, len(coords)+1)
	for _, pt := range coords {
		pairs = append(pairs, fmt.Sprintf("%f %f", pt[1], pt[0]))
	}
	if coords[0][0] != coords[len(coords)-1][0] || coords[0][1] != coords[len(coords)-1][1] {
		pairs = append(pairs, fmt.Sprintf("%f %f", coords[0][1], coords[0][0]))
	}
	return fmt.Sprintf("POLYGON((%s))", strings.Join(pairs, ", "))
}

func (r *ManagementRepo) CreateGeofence(ctx context.Context, userID int, name, color string, coords [][]float64) (*domain.Geofence, error) {
	wkt := buildWKTPolygon(coords)
	query := `
		INSERT INTO geofences (user_id, name, color, area)
		VALUES ($1, $2, $3, ST_GeogFromText($4))
		RETURNING id, user_id, name, color, ST_AsGeoJSON(area)::jsonb, is_active, created_at`

	var g domain.Geofence
	err := r.db.QueryRow(ctx, query, userID, name, color, wkt).Scan(
		&g.ID, &g.UserID, &g.Name, &g.Color, &g.GeoJSON, &g.IsActive, &g.CreatedAt,
	)
	return &g, err
}

func (r *ManagementRepo) UpdateGeofence(ctx context.Context, geofenceID, userID int, name, color string, coords [][]float64) (*domain.Geofence, error) {
	var g domain.Geofence
	var err error

	if len(coords) >= 3 {
		wkt := buildWKTPolygon(coords)
		query := `
			UPDATE geofences
			SET name = $1, color = $2, area = ST_GeogFromText($3)
			WHERE id = $4 AND user_id = $5
			RETURNING id, user_id, name, color, ST_AsGeoJSON(area)::jsonb, is_active, created_at`
		err = r.db.QueryRow(ctx, query, name, color, wkt, geofenceID, userID).Scan(
			&g.ID, &g.UserID, &g.Name, &g.Color, &g.GeoJSON, &g.IsActive, &g.CreatedAt,
		)
	} else {
		query := `
			UPDATE geofences
			SET name = $1, color = $2
			WHERE id = $3 AND user_id = $4
			RETURNING id, user_id, name, color, ST_AsGeoJSON(area)::jsonb, is_active, created_at`
		err = r.db.QueryRow(ctx, query, name, color, geofenceID, userID).Scan(
			&g.ID, &g.UserID, &g.Name, &g.Color, &g.GeoJSON, &g.IsActive, &g.CreatedAt,
		)
	}

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &g, nil
}

func (r *ManagementRepo) DeleteGeofence(ctx context.Context, geofenceID, userID int) error {
	res, err := r.db.Exec(ctx, `DELETE FROM geofences WHERE id = $1 AND user_id = $2`, geofenceID, userID)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *ManagementRepo) GetUserGeofences(ctx context.Context, userID int) ([]domain.Geofence, error) {
	query := `
		SELECT id, user_id, name, color, ST_AsGeoJSON(area)::jsonb, is_active, created_at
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
		if err := rows.Scan(&g.ID, &g.UserID, &g.Name, &g.Color, &g.GeoJSON, &g.IsActive, &g.CreatedAt); err != nil {
			return nil, err
		}
		zones = append(zones, g)
	}
	return zones, rows.Err()
}

// --- Alerts ---

func (r *ManagementRepo) GetUserAlerts(ctx context.Context, userID int, deviceID *int, limit int) ([]domain.AlertEvent, error) {
	query := `
		SELECT a.id, a.device_id, d.name, a.geofence_id, g.name, a.route_id, a.event_type, a.message, a.created_at
		FROM alerts a
		JOIN devices d ON d.id = a.device_id
		LEFT JOIN geofences g ON g.id = a.geofence_id
		WHERE a.user_id = $1 AND ($2::int IS NULL OR a.device_id = $2)
		ORDER BY a.created_at DESC
		LIMIT $3`

	rows, err := r.db.Query(ctx, query, userID, deviceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	alerts := make([]domain.AlertEvent, 0)
	for rows.Next() {
		var item domain.AlertEvent
		if err := rows.Scan(
			&item.ID, &item.DeviceID, &item.DeviceName, &item.GeofenceID, &item.GeofenceName,
			&item.RouteID, &item.EventType, &item.Message, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		alerts = append(alerts, item)
	}
	return alerts, rows.Err()
}
