package domain

import "time"

type Device struct {
	ID            int    `json:"id"`
	UserID        int    `json:"user_id"`
	Name          string `json:"name"`
	DeviceType    string `json:"device_type"`
	IsThisDevice  bool   `json:"is_this_device"`
	APIToken      string `json:"api_token"`
	IsActive      bool   `json:"is_active"`
	ActiveRouteID *int   `json:"active_route_id,omitempty"`
}

type IncomingLocationReq struct {
	Latitude     float64    `json:"latitude" binding:"required,gte=-90,lte=90"`
	Longitude    float64    `json:"longitude" binding:"required,gte=-180,lte=180"`
	Speed        float32    `json:"speed" binding:"gte=0"`
	Accuracy     *float32   `json:"accuracy"`
	BatteryLevel *int16     `json:"battery_level" binding:"omitempty,gte=0,lte=100"`
	RecordedAt   *time.Time `json:"recorded_at"`
}

type AlertEvent struct {
	ID           int64     `json:"id"`
	DeviceID     int       `json:"device_id"`
	DeviceName   string    `json:"device_name"`
	GeofenceID   *int      `json:"geofence_id,omitempty"`
	GeofenceName *string   `json:"geofence_name,omitempty"`
	RouteID      *int      `json:"route_id,omitempty"`
	EventType    string    `json:"event_type"` // "ENTER", "EXIT", "ROUTE_STARTED", "ROUTE_FINISHED"
	Message      string    `json:"message"`
	CreatedAt    time.Time `json:"created_at"`
}

type WSMessage struct {
	Type          string       `json:"type"` // "location_update" або "alert"
	DeviceID      int          `json:"device_id"`
	DeviceName    string       `json:"device_name"`
	Latitude      float64      `json:"latitude,omitempty"`
	Longitude     float64      `json:"longitude,omitempty"`
	Speed         float32      `json:"speed,omitempty"`
	Accuracy      *float32     `json:"accuracy,omitempty"`
	BatteryLevel  *int16       `json:"battery_level,omitempty"`
	ActiveRouteID *int         `json:"active_route_id,omitempty"`
	RecordedAt    time.Time    `json:"recorded_at"`
	Alerts        []AlertEvent `json:"alerts,omitempty"`
}
