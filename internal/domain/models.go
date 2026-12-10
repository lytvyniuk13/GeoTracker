package domain

import (
	"encoding/json"
	"time"
)

type User struct {
	ID           int       `json:"id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	FullName     string    `json:"full_name"`
	CreatedAt    time.Time `json:"created_at"`
}

type Geofence struct {
	ID        int             `json:"id"`
	UserID    int             `json:"user_id"`
	Name      string          `json:"name"`
	GeoJSON   json.RawMessage `json:"geojson"` // Готовий GeoJSON Polygon для рендеру в Leaflet
	IsActive  bool            `json:"is_active"`
	CreatedAt time.Time       `json:"created_at"`
}

type AlertRecord struct {
	ID           int       `json:"id"`
	DeviceID     int       `json:"device_id"`
	DeviceName   string    `json:"device_name"`
	GeofenceID   int       `json:"geofence_id"`
	GeofenceName string    `json:"geofence_name"`
	EventType    string    `json:"event_type"`
	CreatedAt    time.Time `json:"created_at"`
}

// --- Auth DTO ---

type RegisterReq struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=6"`
	FullName string `json:"full_name" binding:"required,min=2"`
}

type LoginReq struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

type AuthResponse struct {
	Token string `json:"token"`
	User  User   `json:"user"`
}

// --- Devices & Geofences DTO ---

type CreateDeviceReq struct {
	Name       string `json:"name" binding:"required,min=2,max=100"`
	DeviceType string `json:"device_type" binding:"required,oneof=phone laptop desktop"`
}

type DeviceWithToken struct {
	ID         int        `json:"id"`
	Name       string     `json:"name"`
	DeviceType string     `json:"device_type"`
	APIToken   string     `json:"api_token"` // Повертаємо користувачу для налаштування трекера
	IsActive   bool       `json:"is_active"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

type CreateGeofenceReq struct {
	Name string `json:"name" binding:"required,min=2,max=100"`
	// Масив точок у форматі [latitude, longitude], як їх віддає Leaflet
	Coordinates [][]float64 `json:"coordinates" binding:"required,min=3"`
}

// --- History DTO ---

type HistoryPoint struct {
	Latitude   float64   `json:"latitude"`
	Longitude  float64   `json:"longitude"`
	Speed      float32   `json:"speed"`
	RecordedAt time.Time `json:"recorded_at"`
}

type RouteHistoryResponse struct {
	DeviceID            int            `json:"device_id"`
	From                time.Time      `json:"from"`
	To                  time.Time      `json:"to"`
	TotalDistanceMeters float64        `json:"total_distance_meters"`
	PointsCount         int            `json:"points_count"`
	Points              []HistoryPoint `json:"points"`
}
