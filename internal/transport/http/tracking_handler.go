package http

import (
	"errors"
	"net/http"

	"geo-tracker/internal/domain"
	"geo-tracker/internal/service"
	"geo-tracker/internal/transport/ws"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type TrackingHandler struct {
	svc      *service.TrackingService
	wsHub    *ws.Hub
	upgrader websocket.Upgrader
}

func NewTrackingHandler(svc *service.TrackingService, wsHub *ws.Hub) *TrackingHandler {
	return &TrackingHandler{
		svc:   svc,
		wsHub: wsHub,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			CheckOrigin:     func(r *http.Request) bool { return true },
		},
	}
}

// DeviceAuthMiddleware перевіряє заголовок X-Device-Token від трекера
func (h *TrackingHandler) DeviceAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := c.GetHeader("X-Device-Token")
		if token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing X-Device-Token header"})
			return
		}

		device, err := h.svc.AuthenticateDevice(c.Request.Context(), token)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or inactive device token"})
			return
		}

		c.Set("device", device)
		c.Next()
	}
}

// PostLocation приймає координати від смартфона або агента: POST /api/locations
func (h *TrackingHandler) PostLocation(c *gin.Context) {
	device := c.MustGet("device").(*domain.Device)

	var req domain.IncomingLocationReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	err := h.svc.ProcessLocation(c.Request.Context(), device, req)
	if err != nil {
		if errors.Is(err, service.ErrLowAccuracy) {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process location"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"status": "ok"})
}

// ServeWS оновлює HTTP-запит до WebSocket: GET /api/ws?token=<JWT>
func (h *TrackingHandler) ServeWS(c *gin.Context) {
	userID := c.GetInt("user_id")
	if userID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized user"})
		return
	}

	conn, err := h.upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}

	client := &ws.Client{
		UserID: userID,
		Conn:   conn,
		Send:   make(chan []byte, 64),
	}
	h.wsHub.Register(client)
}