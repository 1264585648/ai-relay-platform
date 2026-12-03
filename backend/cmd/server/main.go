package main

import (
	"context"
	"log"
	"net/http"

	"ai-relay-platform/internal/adapter"
	"ai-relay-platform/internal/config"
	"ai-relay-platform/internal/database"
	"ai-relay-platform/internal/handler"
	"ai-relay-platform/internal/mockupstream"
	"ai-relay-platform/internal/model"
	"ai-relay-platform/internal/service"

	"github.com/gin-gonic/gin"
)

func main() {
	cfg := config.Load()

	db, err := database.Init(cfg)
	if err != nil {
		log.Fatalf("failed to initialize database: %v", err)
	}

	registry := adapter.NewRegistry()
	authSvc := service.NewAuthService(db, cfg)
	routerSvc := service.NewRouterService(db, cfg, registry)
	ledgerSvc := service.NewLedgerService(db, authSvc)
	resourceSvc := service.NewResourceService(db, cfg, registry, routerSvc)
	pollerSvc := service.NewPollerService(db, cfg, registry, routerSvc, ledgerSvc)

	authH := handler.NewAuthHandler(db, authSvc, ledgerSvc)
	resH := handler.NewResourceHandler(db, resourceSvc)
	upH := handler.NewUpstreamHandler(db, cfg, routerSvc, pollerSvc)
	finH := handler.NewFinanceHandler(db, ledgerSvc)
	proxyH := handler.NewProxyHandler(db)

	r := gin.Default()
	r.Use(handler.CORSMiddleware())

	r.GET("/api/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "ai-relay-platform", "version": "2.0"})
	})

	if cfg.EnableMockServers {
		mockupstream.MountRoutes(r)
	}

	api := r.Group("/api")
	{
		api.POST("/auth/register", authH.Register)
		api.POST("/auth/login", authH.Login)
	}

	auth := api.Group("")
	auth.Use(handler.AuthMiddleware(cfg.JWTSecret, authSvc))
	{
		auth.GET("/me", authH.Me)
		auth.GET("/dashboard/stats", finH.DashboardStats)

		// Agent & Team
		auth.GET("/agent/team", authH.TeamAndPricing)
		auth.POST("/agent/pricing", handler.RequireRoles(model.RoleAgent, model.RoleAdmin), authH.UpdateAgentPricing)

		// Resources (Single & Multi-line Batch Submit, Auto-Compare & Dispatch, Retire)
		auth.GET("/resources", resH.List)
		auth.POST("/resources", resH.Submit)
		auth.POST("/resources/batch", resH.SubmitBatch)
		auth.POST("/resources/:id/dispatch", resH.Dispatch)
		auth.POST("/resources/:id/recall", resH.Recall)
		auth.GET("/resources/dispatch-logs", resH.DispatchLogs)

		// Proxy Pool (aligned with G1 & lk999 exclusive/shared proxy binding)
		auth.GET("/proxies", proxyH.List)
		auth.POST("/proxies/batch", proxyH.BatchImport)
		auth.DELETE("/proxies/:id", proxyH.Delete)

		// Upstreams & Quotes
		auth.GET("/upstreams", upH.List)
		auth.POST("/upstreams", handler.RequireRoles(model.RoleAdmin), upH.Create)
		auth.POST("/upstreams/:id/toggle", handler.RequireRoles(model.RoleAdmin), upH.ToggleStatus)
		auth.POST("/upstreams/refresh-quotes", upH.TriggerRefreshQuotes)
		auth.POST("/upstreams/poll-usage", upH.TriggerPollUsage)

		// Finance, Ledger & Withdrawals
		auth.GET("/finance/overview", finH.Overview)
		auth.POST("/finance/settle", handler.RequireRoles(model.RoleAdmin), finH.TriggerSettlement)
		auth.POST("/finance/withdrawals", finH.RequestWithdrawal)
		auth.POST("/finance/withdrawals/:id/review", handler.RequireRoles(model.RoleAdmin), finH.ReviewWithdrawal)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pollerSvc.StartBackgroundLoops(ctx)

	log.Printf("🚀 AI Relay Platform v2.0 Backend listening on http://127.0.0.1:%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("server exited: %v", err)
	}
}
