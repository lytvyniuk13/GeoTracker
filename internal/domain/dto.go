package domain

import "time"

// Device представляє пристрій із таблиці devices
type Device struct {
	ID         int    `json:"id"`
	UserID     int    `json:"user_id"`
	Name       string `json:"name"`
	DeviceType string `json:"device_type"`
	APIToken   string `json:"-"`
	IsActive   bool   `json:"is_active"`
}

// IncomingLocationReq — JSON, який надсилає смартфон або агент на ПК
type IncomingLocationReq struct {
	Latitude     float64    `json:"latitude" binding:"required,gte=-90,lte=90"`
	Longitude    float64    `json:"longitude" binding:"required,gte=-180,lte=180"`
	Speed        float32    `json:"speed" binding:"gte=0"`
	Accuracy     *float32   `json:"accuracy"`
	BatteryLevel *int16     `json:"battery_level" binding:"omitempty,gte=0,lte=100"`
	RecordedAt   *time.Time `json:"recorded_at"`
}

// GeofenceAlertEvent — подія перетину геозони
type GeofenceAlertEvent struct {
	GeofenceID   int       `json:"geofence_id"`
	GeofenceName string    `json:"geofence_name"`
	EventType    string    `json:"event_type"` // "ENTER" або "EXIT"
	CreatedAt    time.Time `json:"created_at"`
}

// WSMessage — пакет реального часу, який отримує браузер диспетчера
type WSMessage struct {
	Type         string               `json:"type"` // "location_update"
	DeviceID     int                  `json:"device_id"`
	DeviceName   string               `json:"device_name"`
	Latitude     float64              `json:"latitude"`
	Longitude    float64              `json:"longitude"`
	Speed        float32              `json:"speed"`
	BatteryLevel *int16               `json:"battery_level,omitempty"`
	RecordedAt   time.Time            `json:"recorded_at"`
	Alerts       []GeofenceAlertEvent `json:"alerts,omitempty"`
}
