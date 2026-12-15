package http

import (
	"errors"
	"net/http"
	"strconv"

	"geo-tracker/internal/domain"
	"geo-tracker/internal/repository"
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
		c.JSON(http.StatusConflict, gin.H{"error": "користувач із таким email вже існує"})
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
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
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
		if errors.Is(err, repository.ErrDeviceAlreadyExists) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "не вдалося створити пристрій"})
		return
	}
	c.JSON(http.StatusCreated, device)
}

func (h *ManagementHandler) ConnectDevice(c *gin.Context) {
	userID := c.GetInt("user_id")
	var req domain.ConnectDeviceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "введіть коректний токен пристрою"})
		return
	}

	device, err := h.mgmtSvc.ConnectDevice(c.Request.Context(), userID, req)
	if err != nil {
		if errors.Is(err, repository.ErrTokenNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "не вдалося під'єднати пристрій"})
		return
	}
	c.JSON(http.StatusOK, device)
}

func (h *ManagementHandler) ListDevices(c *gin.Context) {
	userID := c.GetInt("user_id")
	devices, err := h.mgmtSvc.ListDevices(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "помилка отримання списку пристроїв"})
		return
	}
	c.JSON(http.StatusOK, devices)
}

func (h *ManagementHandler) DeleteDevice(c *gin.Context) {
	userID := c.GetInt("user_id")
	deviceID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некоректний ID пристрою"})
		return
	}

	if err := h.mgmtSvc.DeleteDevice(c.Request.Context(), deviceID, userID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "пристрій не знайдено"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "помилка видалення пристрою"})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *ManagementHandler) RenameDevice(c *gin.Context) {
	userID := c.GetInt("user_id")
	deviceID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некоректний ID пристрою"})
		return
	}

	var req domain.RenameDeviceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "введіть коректну назву пристрою"})
		return
	}

	if err := h.mgmtSvc.RenameDevice(c.Request.Context(), deviceID, userID, req.Name); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "пристрій не знайдено"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "не вдалося перейменувати пристрій"})
		return
	}
	c.Status(http.StatusNoContent)
}

// --- Routes (Панель моніторингу) ---

func (h *ManagementHandler) StartRoute(c *gin.Context) {
	userID := c.GetInt("user_id")
	deviceID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некоректний ID пристрою"})
		return
	}

	route, err := h.mgmtSvc.StartRouteRecording(c.Request.Context(), userID, deviceID)
	if err != nil {
		if errors.Is(err, service.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "не вдалося почати запис маршруту"})
		return
	}
	c.JSON(http.StatusOK, route)
}

func (h *ManagementHandler) StopRoute(c *gin.Context) {
	userID := c.GetInt("user_id")
	deviceID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некоректний ID пристрою"})
		return
	}

	route, err := h.mgmtSvc.StopRouteRecording(c.Request.Context(), userID, deviceID)
	if err != nil {
		if errors.Is(err, service.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, repository.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "активний запис маршруту не знайдено"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "не вдалося зупинити запис маршруту"})
		return
	}
	c.JSON(http.StatusOK, route)
}

func (h *ManagementHandler) ListDeviceRoutes(c *gin.Context) {
	userID := c.GetInt("user_id")
	deviceID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некоректний ID пристрою"})
		return
	}

	routes, err := h.mgmtSvc.ListDeviceRoutes(c.Request.Context(), userID, deviceID)
	if err != nil {
		if errors.Is(err, service.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "помилка завантаження маршрутів"})
		return
	}
	c.JSON(http.StatusOK, routes)
}

func (h *ManagementHandler) GetRouteDetails(c *gin.Context) {
	userID := c.GetInt("user_id")
	routeID, err := strconv.Atoi(c.Param("routeId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некоректний ID маршруту"})
		return
	}

	details, err := h.mgmtSvc.GetRouteDetails(c.Request.Context(), userID, routeID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "маршрут не знайдено"})
		return
	}
	c.JSON(http.StatusOK, details)
}

func (h *ManagementHandler) RenameRoute(c *gin.Context) {
	userID := c.GetInt("user_id")
	routeID, err := strconv.Atoi(c.Param("routeId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некоректний ID маршруту"})
		return
	}

	var req domain.RenameRouteReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.mgmtSvc.RenameRoute(c.Request.Context(), userID, routeID, req.Name); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "маршрут не знайдено"})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *ManagementHandler) DeleteRoute(c *gin.Context) {
	userID := c.GetInt("user_id")
	routeID, err := strconv.Atoi(c.Param("routeId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некоректний ID маршруту"})
		return
	}

	if err := h.mgmtSvc.DeleteRoute(c.Request.Context(), userID, routeID); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "маршрут не знайдено"})
		return
	}
	c.Status(http.StatusNoContent)
}

// --- Tracker Self-Control (Керування маршрутом зі сторінки tracker.html) ---

func (h *ManagementHandler) TrackerMe(c *gin.Context) {
	device := c.MustGet("device").(*domain.Device)
	c.JSON(http.StatusOK, device)
}

func (h *ManagementHandler) TrackerStartRoute(c *gin.Context) {
	device := c.MustGet("device").(*domain.Device)
	route, err := h.mgmtSvc.StartRouteRecording(c.Request.Context(), device.UserID, device.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "не вдалося почати запис маршруту"})
		return
	}
	c.JSON(http.StatusOK, route)
}

func (h *ManagementHandler) TrackerStopRoute(c *gin.Context) {
	device := c.MustGet("device").(*domain.Device)
	route, err := h.mgmtSvc.StopRouteRecording(c.Request.Context(), device.UserID, device.ID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "активний запис не знайдено"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "не вдалося зупинити запис маршруту"})
		return
	}
	c.JSON(http.StatusOK, route)
}

// --- Geofences & Alerts ---

func (h *ManagementHandler) CreateGeofence(c *gin.Context) {
	userID := c.GetInt("user_id")
	var req domain.CreateGeofenceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	gf, err := h.mgmtSvc.CreateGeofence(c.Request.Context(), userID, req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "помилка створення геозони"})
		return
	}
	c.JSON(http.StatusCreated, gf)
}

func (h *ManagementHandler) UpdateGeofence(c *gin.Context) {
	userID := c.GetInt("user_id")
	gfID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некоректний ID геозони"})
		return
	}

	var req domain.UpdateGeofenceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	gf, err := h.mgmtSvc.UpdateGeofence(c.Request.Context(), userID, gfID, req)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "геозону не знайдено"})
		return
	}
	c.JSON(http.StatusOK, gf)
}

func (h *ManagementHandler) DeleteGeofence(c *gin.Context) {
	userID := c.GetInt("user_id")
	gfID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некоректний ID геозони"})
		return
	}

	if err := h.mgmtSvc.DeleteGeofence(c.Request.Context(), userID, gfID); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "геозону не знайдено"})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *ManagementHandler) ListGeofences(c *gin.Context) {
	userID := c.GetInt("user_id")
	zones, err := h.mgmtSvc.ListGeofences(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "помилка завантаження геозон"})
		return
	}
	c.JSON(http.StatusOK, zones)
}

func (h *ManagementHandler) ListAlerts(c *gin.Context) {
	userID := c.GetInt("user_id")
	var deviceIDPtr *int
	if rawDevID := c.Query("device_id"); rawDevID != "" && rawDevID != "all" {
		if parsedID, err := strconv.Atoi(rawDevID); err == nil && parsedID > 0 {
			deviceIDPtr = &parsedID
		}
	}

	alerts, err := h.mgmtSvc.ListAlerts(c.Request.Context(), userID, deviceIDPtr)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "помилка завантаження сповіщень"})
		return
	}
	c.JSON(http.StatusOK, alerts)
}
