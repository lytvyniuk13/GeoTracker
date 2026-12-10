package main

import (
	"context"
	"log"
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

	// Очікуємо готовності БД під час старту контейнера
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
	mgmtSvc := service.NewManagementService(mgmtRepo)

	trackingHandler := transportHTTP.NewTrackingHandler(trackingSvc, wsHub)
	mgmtHandler := transportHTTP.NewManagementHandler(authSvc, mgmtSvc)

	r := gin.Default()
	r.Static("/web", "./web")

	api := r.Group("/api")
	{
		auth := api.Group("/auth")
		{
			auth.POST("/register", mgmtHandler.Register)
			auth.POST("/login", mgmtHandler.Login)
		}

		api.POST("/locations", trackingHandler.DeviceAuthMiddleware(), trackingHandler.PostLocation)

		protected := api.Group("")
		protected.Use(transportHTTP.JWTAuthMiddleware(authSvc))
		{
			protected.GET("/ws", trackingHandler.ServeWS)

			protected.POST("/devices", mgmtHandler.CreateDevice)
			protected.GET("/devices", mgmtHandler.ListDevices)
			protected.DELETE("/devices/:id", mgmtHandler.DeleteDevice)
			protected.GET("/devices/:id/history", mgmtHandler.GetHistory)

			protected.POST("/geofences", mgmtHandler.CreateGeofence)
			protected.GET("/geofences", mgmtHandler.ListGeofences)
			protected.GET("/alerts", mgmtHandler.ListAlerts)
		}
	}

	log.Printf("GeoTracker server running on :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatal(err)
	}
}