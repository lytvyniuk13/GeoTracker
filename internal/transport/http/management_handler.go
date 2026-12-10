package http

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"geo-tracker/internal/domain"
	"geo-tracker/internal/service"
	"github.com/gin-gonic/gin"
)

type ManagementHandler struct {
	authSvc *service.AuthService
	mgmtSvc *service.ManagementService
}

func NewManagementHandler(authSvc *service.AuthService, mgmtSvc *service.ManagementService) *ManagementHandler {
	return &ManagementHandler{authSvc: authSvc, mgmtSvc: mgmtSvc}
}

// --- Auth ---

func (h *ManagementHandler) Register(c *gin.Context) {
	var req domain.RegisterReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	resp, err := h.authSvc.Register(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "email already exists or invalid data"})
		return
	}
	c.JSON(http.StatusCreated, resp)
}

func (h *ManagementHandler) Login(c *gin.Context) {
	var req domain.LoginReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	resp, err := h.authSvc.Login(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, service.ErrInvalidCredentials) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "login failed"})
		return
	}
	c.JSON(http.StatusOK, resp)
}

// --- Devices ---

func (h *ManagementHandler) CreateDevice(c *gin.Context) {
	userID := c.GetInt("user_id")
	var req domain.CreateDeviceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	device, err := h.mgmtSvc.CreateDevice(c.Request.Context(), userID, req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create device"})
		return
	}
	c.JSON(http.StatusCreated, device)
}

func (h *ManagementHandler) ListDevices(c *gin.Context) {
	userID := c.GetInt("user_id")
	devices, err := h.mgmtSvc.ListDevices(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch devices"})
		return
	}
	c.JSON(http.StatusOK, devices)
}

func (h *ManagementHandler) DeleteDevice(c *gin.Context) {
	userID := c.GetInt("user_id")
	deviceID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid device id"})
		return
	}

	if err := h.mgmtSvc.DeleteDevice(c.Request.Context(), deviceID, userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete device"})
		return
	}
	c.Status(http.StatusNoContent)
}

// --- History & Distance ---

// GetHistory обробляє GET /api/devices/:id/history?from=2026-12-10T00:00:00Z&to=2026-12-10T23:59:59Z
func (h *ManagementHandler) GetHistory(c *gin.Context) {
	userID := c.GetInt("user_id")
	deviceID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid device id"})
		return
	}

	to := time.Now().UTC()
	from := to.Add(-24 * time.Hour) // За замовчуванням — останні 24 години

	if fromStr := c.Query("from"); fromStr != "" {
		if parsed, err := time.Parse(time.RFC3339, fromStr); err == nil {
			from = parsed.UTC()
		}
	}
	if toStr := c.Query("to"); toStr != "" {
		if parsed, err := time.Parse(time.RFC3339, toStr); err == nil {
			to = parsed.UTC()
		}
	}

	history, err := h.mgmtSvc.GetDeviceHistory(c.Request.Context(), userID, deviceID, from, to)
	if err != nil {
		if errors.Is(err, service.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch route history"})
		return
	}

	c.JSON(http.StatusOK, history)
}

// --- Geofences & Alerts ---

func (h *ManagementHandler) CreateGeofence(c *gin.Context) {
	userID := c.GetInt("user_id")
	var req domain.CreateGeofenceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	zone, err := h.mgmtSvc.CreateGeofence(c.Request.Context(), userID, req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create geofence"})
		return
	}
	c.JSON(http.StatusCreated, zone)
}

func (h *ManagementHandler) ListGeofences(c *gin.Context) {
	userID := c.GetInt("user_id")
	zones, err := h.mgmtSvc.ListGeofences(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch geofences"})
		return
	}
	c.JSON(http.StatusOK, zones)
}

func (h *ManagementHandler) ListAlerts(c *gin.Context) {
	userID := c.GetInt("user_id")
	alerts, err := h.mgmtSvc.ListAlerts(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch alerts"})
		return
	}
	c.JSON(http.StatusOK, alerts)
}