package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"geo-tracker/internal/config"
	"geo-tracker/internal/repository"
	"geo-tracker/internal/service"
	transportHTTP "geo-tracker/internal/transport/http"
	"geo-tracker/internal/transport/ws"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	cfg := config.Load()
	gin.SetMode(cfg.GinMode)

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("unable to create connection pool: %v", err)
	}
	defer pool.Close()

	for i := 1; i <= 10; i++ {
		if err = pool.Ping(ctx); err == nil {
			break
		}
		log.Printf("waiting for database (%d/10): %v", i, err)
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		log.Fatalf("database is unreachable: %v", err)
	}

	wsHub := ws.NewHub()

	trackingRepo := repository.NewTrackingRepo(pool)
	mgmtRepo := repository.NewManagementRepo(pool)

	trackingSvc := service.NewTrackingService(trackingRepo, wsHub)
	authSvc := service.NewAuthService(mgmtRepo, cfg.JWTSecret)
	mgmtSvc := service.NewManagementService(mgmtRepo, trackingRepo, wsHub)

	trackingHandler := transportHTTP.NewTrackingHandler(trackingSvc, wsHub)
	mgmtHandler := transportHTTP.NewManagementHandler(authSvc, mgmtSvc)

	r := gin.Default()
	r.Static("/web", "./web")
	r.GET("/", func(c *gin.Context) {
		c.Redirect(http.StatusFound, "/web/index.html")
	})

	api := r.Group("/api")
	{
		auth := api.Group("/auth")
		{
			auth.POST("/register", mgmtHandler.Register)
			auth.POST("/login", mgmtHandler.Login)
		}

		// Маршрути для пристроїв-трекерів (захист за X-Device-Token)
		tracker := api.Group("")
		tracker.Use(trackingHandler.DeviceAuthMiddleware())
		{
			tracker.POST("/locations", trackingHandler.PostLocation)
			tracker.GET("/tracker/me", mgmtHandler.TrackerMe)
			tracker.POST("/tracker/routes/start", mgmtHandler.TrackerStartRoute)
			tracker.POST("/tracker/routes/stop", mgmtHandler.TrackerStopRoute)
		}

		// Захищені маршрути панелі моніторингу (JWT)
		protected := api.Group("")
		protected.Use(transportHTTP.JWTAuthMiddleware(authSvc))
		{
			protected.GET("/ws", trackingHandler.ServeWS)

			protected.POST("/devices", mgmtHandler.CreateDevice)
			protected.GET("/devices", mgmtHandler.ListDevices)
			protected.DELETE("/devices/:id", mgmtHandler.DeleteDevice)

			protected.POST("/devices/:id/routes/start", mgmtHandler.StartRoute)
			protected.POST("/devices/:id/routes/stop", mgmtHandler.StopRoute)
			protected.POST("/devices/connect", mgmtHandler.ConnectDevice)
			protected.GET("/devices/:id/routes", mgmtHandler.ListDeviceRoutes)
			protected.PATCH("/devices/:id", mgmtHandler.RenameDevice)

			protected.GET("/routes/:routeId", mgmtHandler.GetRouteDetails)
			protected.PATCH("/routes/:routeId", mgmtHandler.RenameRoute)
			protected.DELETE("/routes/:routeId", mgmtHandler.DeleteRoute)

			protected.POST("/geofences", mgmtHandler.CreateGeofence)
			protected.PUT("/geofences/:id", mgmtHandler.UpdateGeofence)
			protected.DELETE("/geofences/:id", mgmtHandler.DeleteGeofence)
			protected.GET("/geofences", mgmtHandler.ListGeofences)

			protected.GET("/alerts", mgmtHandler.ListAlerts)
		}
	}

	log.Printf("GeoTracker server running on :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatal(err)
	}
}
