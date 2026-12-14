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

type DeviceWithDetails struct {
	ID            int        `json:"id"`
	Name          string     `json:"name"`
	DeviceType    string     `json:"device_type"`
	IsThisDevice  bool       `json:"is_this_device"`
	IsConnected   bool       `json:"is_connected"`
	Watchers      []string   `json:"watchers,omitempty"`
	APIToken      string     `json:"api_token"`
	IsActive      bool       `json:"is_active"`
	LastSeenAt    *time.Time `json:"last_seen_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	LastLatitude  *float64   `json:"last_latitude,omitempty"`
	LastLongitude *float64   `json:"last_longitude,omitempty"`
	LastSpeed     *float32   `json:"last_speed,omitempty"`
	LastBattery   *int16     `json:"last_battery,omitempty"`
	ActiveRouteID *int       `json:"active_route_id,omitempty"`
	ClientUID     *string    `json:"client_uid"`
}

type Route struct {
	ID             int        `json:"id"`
	DeviceID       int        `json:"device_id"`
	Name           string     `json:"name"`
	Status         string     `json:"status"`
	StartedAt      time.Time  `json:"started_at"`
	EndedAt        *time.Time `json:"ended_at,omitempty"`
	DistanceMeters float64    `json:"distance_meters"`
	AvgSpeed       float32    `json:"avg_speed"`
	PointsCount    int        `json:"points_count"`
}

type RoutePoint struct {
	ID           int64     `json:"id"`
	Latitude     float64   `json:"latitude"`
	Longitude    float64   `json:"longitude"`
	Speed        float32   `json:"speed"`
	Accuracy     *float32  `json:"accuracy,omitempty"`
	BatteryLevel *int16    `json:"battery_level,omitempty"`
	RecordedAt   time.Time `json:"recorded_at"`
}

type RouteDetailsResponse struct {
	Route  Route        `json:"route"`
	Points []RoutePoint `json:"points"`
}

type Geofence struct {
	ID        int             `json:"id"`
	UserID    int             `json:"user_id"`
	Name      string          `json:"name"`
	Color     string          `json:"color"`
	GeoJSON   json.RawMessage `json:"geojson"`
	IsActive  bool            `json:"is_active"`
	CreatedAt time.Time       `json:"created_at"`
}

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

type CreateDeviceReq struct {
	Name         string `json:"name" binding:"required,min=2,max=100"`
	DeviceType   string `json:"device_type" binding:"required,oneof=phone tablet laptop desktop"`
	IsThisDevice bool   `json:"is_this_device"`
	ClientUID    string `json:"client_uid"`
}

type ConnectDeviceReq struct {
	APIToken string `json:"api_token" binding:"required,min=4,max=64"`
	Name     string `json:"name" binding:"max=100"`
}

type CreateGeofenceReq struct {
	Name        string      `json:"name" binding:"required,min=2,max=100"`
	Color       string      `json:"color" binding:"required"`
	Coordinates [][]float64 `json:"coordinates" binding:"required,min=3"`
}

type UpdateGeofenceReq struct {
	Name        string      `json:"name" binding:"required,min=2,max=100"`
	Color       string      `json:"color" binding:"required"`
	Coordinates [][]float64 `json:"coordinates"`
}

type RenameRouteReq struct {
	Name string `json:"name" binding:"required,min=1,max=150"`
}

type RenameDeviceReq struct {
	Name string `json:"name" binding:"required,min=1,max=100"`
}
