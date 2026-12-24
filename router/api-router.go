package router

import (
	"github.com/songquanpeng/one-api/controller"
	"github.com/songquanpeng/one-api/middleware"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

func SetApiRouter(router *gin.Engine) {
	router.Use(middleware.CORS())
	apiRouter := router.Group("/api")
	apiRouter.Use(gzip.Gzip(gzip.DefaultCompression))
	apiRouter.Use(middleware.GlobalAPIRateLimit())
	apiRouter.Use(middleware.CSRFProtect())
	apiRouter.Use(middleware.BehaviorAudit())
	{
		apiRouter.GET("/status", controller.GetStatus)
		apiRouter.GET("/models", middleware.UserAuth(), controller.DashboardListModels)
		apiRouter.GET("/notice", controller.GetNotice)
		apiRouter.GET("/about", controller.GetAbout)
		apiRouter.GET("/home_page_content", controller.GetHomePageContent)
		apiRouter.GET("/model-plaza", controller.GetModelPlaza)
		apiRouter.GET("/model-plaza/metrics/all", controller.GetAllModelMetricsMini)
		apiRouter.GET("/model-plaza/metrics/detail", middleware.TryUserAuth(), controller.GetModelMetricsDetail)
		apiRouter.GET("/model-plaza/metrics/timeseries", controller.GetModelMetricsTimeSeries)
		apiRouter.POST("/stripe/webhook", middleware.GlobalWebRateLimit(), controller.StripeWebhook)
		apiRouter.GET("/verification", middleware.CriticalRateLimit(), middleware.TurnstileCheck(), controller.SendEmailVerification)
		apiRouter.GET("/reset_password", middleware.CriticalRateLimit(), middleware.TurnstileCheck(), controller.SendPasswordResetEmail)
		apiRouter.POST("/user/reset", middleware.CriticalRateLimit(), controller.ResetPassword)
		apiRouter.GET("/oauth/state", middleware.CriticalRateLimit(), controller.GenerateOAuthCode)
		apiRouter.GET("/oauth/github", middleware.CriticalRateLimit(), controller.GithubOAuth)
		apiRouter.GET("/oauth/github/callback", middleware.CriticalRateLimit(), controller.GithubOAuthCallback)
		apiRouter.GET("/oauth/google", middleware.CriticalRateLimit(), controller.GoogleOAuth)
		apiRouter.GET("/oauth/google/callback", middleware.CriticalRateLimit(), controller.GoogleOAuthCallback)
		apiRouter.GET("/oauth/wechat", middleware.CriticalRateLimit(), controller.WeChatAuth)
		apiRouter.GET("/oauth/wechat/bind", middleware.CriticalRateLimit(), middleware.UserAuth(), controller.WeChatBind)
		apiRouter.GET("/oauth/email/bind", middleware.CriticalRateLimit(), middleware.UserAuth(), controller.EmailBind)

		userRoute := apiRouter.Group("/user")
		{
			userRoute.POST("/register", middleware.CriticalRateLimit(), middleware.TurnstileCheck(), controller.Register)
			userRoute.POST("/login", middleware.CriticalRateLimit(), controller.Login)
			userRoute.POST("/logout", controller.Logout)
			userRoute.GET("/logout", controller.Logout)
			userRoute.POST("/mfa/setup", middleware.CriticalRateLimit(), controller.MfaSetup)
			userRoute.POST("/mfa/enable", middleware.CriticalRateLimit(), controller.MfaEnable)
			userRoute.POST("/mfa/verify", middleware.CriticalRateLimit(), controller.MfaVerify)
			userRoute.POST("/epay/notify", controller.EpayNotify)
			userRoute.GET("/epay/notify", controller.EpayNotify)

			selfRoute := userRoute.Group("/")
			selfRoute.Use(middleware.UserAuth())
			{
				selfRoute.GET("/self", controller.GetSelf)
				selfRoute.PUT("/self", controller.UpdateSelf)
				selfRoute.DELETE("/self", controller.DeleteSelf)
				selfRoute.POST("/reauth", middleware.CriticalRateLimit(), controller.Reauth)
				selfRoute.POST("/token", middleware.RequireStepUp(), controller.GenerateAccessToken)
				selfRoute.GET("/aff", controller.GetAffCode)
				selfRoute.POST("/topup", controller.TopUp)
				selfRoute.GET("/topup/info", controller.GetEpayTopUpInfo)
				selfRoute.GET("/topup/self", controller.GetUserTopUps)
				selfRoute.POST("/pay", middleware.CriticalRateLimit(), controller.RequestEpay)
				selfRoute.POST("/amount", controller.RequestAmount)
				selfRoute.POST("/stripe/pay", middleware.CriticalRateLimit(), controller.RequestStripePay)
				selfRoute.POST("/stripe/amount", controller.RequestStripeAmount)
			}

			// 长期访问密钥管理：仅管理员，且只接受登录会话或管理令牌；签发需二次验证。
			apiKeyRoute := userRoute.Group("/api_keys")
			apiKeyRoute.Use(middleware.AdminAuth())
			{
				apiKeyRoute.GET("", controller.ListApiAccessKeys)
				apiKeyRoute.POST("", middleware.CriticalRateLimit(), middleware.RequireStepUp(), controller.CreateApiAccessKey)
				apiKeyRoute.DELETE("/:id", controller.RevokeApiAccessKey)
			}

			adminRoute := userRoute.Group("/")
			adminRoute.Use(middleware.AdminAuth(), middleware.RequireStepUpForWrite())
			{
				adminRoute.GET("/", controller.GetAllUsers)
				adminRoute.GET("/search", controller.SearchUsers)
				adminRoute.GET("/:id", controller.GetUser)
				adminRoute.POST("/", controller.CreateUser)
				adminRoute.POST("/manage", controller.ManageUser)
				adminRoute.PUT("/", controller.UpdateUser)
				adminRoute.POST("/batchdelete", controller.BatchDelteUser)
				adminRoute.DELETE("/:id", controller.DeleteUser)
				adminRoute.GET("/topup", controller.GetUserTopUps)
				adminRoute.POST("/topup/complete", controller.CompleteTopUp)
			}
		}
		optionRoute := apiRouter.Group("/option")
		optionRoute.Use(middleware.RootAuth(), middleware.RequireStepUpForWrite())
		{
			optionRoute.GET("/", controller.GetOptions)
			optionRoute.PUT("/", controller.UpdateOption)
		}

		auditAdminRoute := apiRouter.Group("/audit")
		auditAdminRoute.Use(middleware.RootAuth())
		{
			auditAdminRoute.POST("/compaction", controller.TriggerAuditCompaction)
		}

		// 模型价格管理相关路由（需要管理员权限）
		pricingRoute := apiRouter.Group("/pricing")
		pricingRoute.Use(middleware.AdminAuth(), middleware.RequireStepUpForWrite())
		{
			pricingRoute.GET("/models", controller.GetModelPrices)              // 获取所有模型价格信息
			pricingRoute.GET("/unset", controller.GetUnsetRatioModels)          // 获取未设置倍率的模型
			pricingRoute.PUT("/model", controller.UpdateModelRatio)             // 更新单个模型倍率
			pricingRoute.PUT("/models/batch", controller.BatchUpdateModelRatio) // 批量更新模型倍率
		}

		// 测试通知相关路由（需要管理员权限）
		testRoute := apiRouter.Group("/test")
		testRoute.Use(middleware.AdminAuth(), middleware.RequireStepUpForWrite())
		{
			testRoute.POST("/smtp", controller.TestSMTP)
			testRoute.POST("/feishu", controller.TestFeishuWebhook)
		}

		// 分组等级配置管理路由（需要管理员权限）
		groupConfigRoute := apiRouter.Group("/group-config")
		groupConfigRoute.Use(middleware.AdminAuth(), middleware.RequireStepUpForWrite())
		{
			groupConfigRoute.GET("/", controller.GetAllGroupConfigs)
			groupConfigRoute.POST("/", controller.CreateGroupConfigHandler)
			groupConfigRoute.PUT("/", controller.UpdateGroupConfigHandler)
			groupConfigRoute.DELETE("/:id", controller.DeleteGroupConfigHandler)
		}

		// 渠道查看与模型测试不要求 step-up：查看接口不返回明文 key，测试接口在服务端内部取 key，
		// 错误文本统一经脱敏处理。编辑类写操作仍在下方 channelRoute 中要求 step-up。
		channelViewRoute := apiRouter.Group("/channel")
		channelViewRoute.Use(middleware.AdminAuth())
		{
			channelViewRoute.GET("/", controller.GetAllChannels)
			channelViewRoute.GET("/search", controller.SearchChannels)
			channelViewRoute.GET("/models", controller.ListModels)
			channelViewRoute.GET("/models_by_id", controller.GetChannelModelsById)
			channelViewRoute.GET("/types", controller.ListTypes)
			channelViewRoute.GET("/model/details", controller.ListModelDetails)
			channelViewRoute.GET("/models_overview", controller.ListModelsOverview)
			channelViewRoute.GET("/model_channels", controller.ListModelChannels)
			// 获取上游模型列表（必须在 /:id 之前注册）
			channelViewRoute.GET("/fetch_models/:id", controller.FetchUpstreamModels)
			channelViewRoute.GET("/:id", controller.GetChannel)
			channelViewRoute.GET("/test", controller.TestChannels)
			channelViewRoute.POST("/test/:id", controller.TestChannel)
			channelViewRoute.POST("/model_channel_test", controller.TestModelChannel)
			channelViewRoute.GET("/update_balance", controller.UpdateAllChannelsBalance)
			channelViewRoute.GET("/update_balance/:id", controller.UpdateChannelBalance)
			channelViewRoute.GET("/clear_quota/:id", controller.ClearChannelQuota)

			// 多Key管理相关只读接口
			channelViewRoute.GET("/:id/keys/stats", controller.GetChannelKeyStats)
			channelViewRoute.GET("/:id/keys/details", controller.GetChannelKeyDetails)
			channelViewRoute.GET("/:id/keys/health", controller.GetChannelKeyHealthStatus)
		}

		channelRoute := apiRouter.Group("/channel")
		channelRoute.Use(middleware.AdminAuth(), middleware.RequireStepUpForWrite())
		{
			channelRoute.PUT("/model_channel_priority", controller.UpdateModelChannelPriority)
			channelRoute.POST("/model_channel_enable", controller.BatchEnableModelChannel)
			channelRoute.POST("/fetch_models", controller.FetchModels)
			channelRoute.POST("/", controller.AddChannel)
			channelRoute.PUT("/", controller.UpdateChannel)
			channelRoute.POST("/batchdelete", controller.BatchDelteChannel)
			channelRoute.POST("/disabled", controller.BatchDisableChannel)
			channelRoute.DELETE("/disabled", controller.BatchEnableChannel)
			channelRoute.DELETE("/:id", controller.DeleteChannel)
			channelRoute.POST("/copy/:id", controller.CopyChannel)

			// 多Key管理相关写接口
			channelRoute.POST("/keys/import", controller.BatchImportChannelKeys)
			channelRoute.POST("/keys/toggle", controller.ToggleChannelKey)
			channelRoute.POST("/keys/batch-toggle", controller.BatchToggleChannelKeys)
			channelRoute.POST("/keys/batch-toggle-by-batch", controller.ToggleChannelKeysByBatch)
			channelRoute.POST("/keys/retry", controller.RetryChannelKey)
			channelRoute.POST("/keys/delete-disabled", controller.DeleteDisabledKeys)
			channelRoute.POST("/keys/fix-status", controller.FixMultiKeyChannelStatus)
			channelRoute.PUT("/multi-key/settings", controller.UpdateChannelMultiKeySettings)
			channelRoute.POST("/upstream_updates/detect", controller.DetectChannelUpstreamModelUpdates)
			channelRoute.POST("/upstream_updates/apply", controller.ApplyChannelUpstreamModelUpdates)
			channelRoute.POST("/upstream_updates/detect_all", controller.DetectAllChannelUpstreamModelUpdates)
			channelRoute.POST("/upstream_updates/apply_all", controller.ApplyAllChannelUpstreamModelUpdates)
			channelRoute.POST("/upstream_updates/probe", controller.ProbeChannelUpstreamModels)
		}
		affinityRoute := apiRouter.Group("/affinity")
		affinityRoute.Use(middleware.AdminAuth(), middleware.RequireStepUpForWrite())
		{
			affinityRoute.GET("/config", controller.GetAffinityConfig)
			affinityRoute.PUT("/config", controller.UpdateAffinityConfig)
			affinityRoute.GET("/cache", controller.GetAffinityCacheStats)
			affinityRoute.DELETE("/cache", controller.ClearAffinityCache)
		}
		tokenRoute := apiRouter.Group("/token")
		tokenRoute.Use(middleware.UserAuth(), middleware.RequireStepUpForWrite())
		{
			tokenRoute.GET("/", controller.GetAllTokens)
			tokenRoute.GET("/search", controller.SearchTokens)
			tokenRoute.GET("/:id", controller.GetToken)
			tokenRoute.POST("/", controller.AddToken)
			tokenRoute.PUT("/", controller.UpdateToken)
			tokenRoute.POST("/batchdelete", controller.BatchDeleteToken)
			tokenRoute.DELETE("/:id", controller.DeleteToken)
		}
		redemptionRoute := apiRouter.Group("/redemption")
		redemptionRoute.Use(middleware.AdminAuth(), middleware.RequireStepUpForWrite())
		{
			redemptionRoute.GET("/", controller.GetAllRedemptions)
			redemptionRoute.GET("/search", controller.SearchRedemptions)
			redemptionRoute.GET("/:id", controller.GetRedemption)
			redemptionRoute.POST("/", controller.AddRedemption)
			redemptionRoute.PUT("/", controller.UpdateRedemption)
			redemptionRoute.POST("/batchdelete", controller.BatchDeleteRedemption)
			redemptionRoute.DELETE("/:id", controller.DeleteRedemption)
		}
		apiRouter.POST("/statistics/requests", middleware.UserAuth(), controller.GetRequestStatistics)
		apiRouter.POST("/statistics/models/requests", middleware.UserAuth(), controller.GetModelRequestStatistics)

		logRoute := apiRouter.Group("/log")
		logRoute.GET("/", middleware.AdminAuth(), controller.GetAllLogs)
		logRoute.DELETE("/", middleware.AdminAuth(), controller.DeleteHistoryLogs)
		logRoute.GET("/stat", middleware.AdminAuth(), controller.GetLogsStat)
		logRoute.GET("/stat/performance", middleware.AdminAuth(), controller.GetLogsPerformanceStat)
		logRoute.GET("/self/stat", middleware.UserAuth(), controller.GetLogsSelfStat)
		logRoute.GET("/self/stat/performance", middleware.UserAuth(), controller.GetLogsSelfPerformanceStat)
		logRoute.GET("/search", middleware.AdminAuth(), controller.SearchAllLogs)
		logRoute.GET("/self", middleware.UserAuth(), controller.GetUserLogs)
		logRoute.GET("/self/search", middleware.UserAuth(), controller.SearchUserLogs)
		groupRoute := apiRouter.Group("/group")
		groupRoute.Use(middleware.AdminAuth())
		{
			groupRoute.GET("/", controller.GetGroups)
		}
		auditRoute := apiRouter.Group("/audit")
		auditRoute.Use(middleware.AdminAuth())
		{
			auditRoute.GET("/logs", controller.GetAuditLogs)
			auditRoute.GET("/detail", controller.GetAuditDetail)
			auditRoute.GET("/events", controller.GetUserAuditLogs)
			auditRoute.GET("/events/:id", controller.GetUserAuditLogDetail)
		}
		auditEventsSelfRoute := apiRouter.Group("/audit/events/self")
		auditEventsSelfRoute.Use(middleware.UserAuth())
		{
			auditEventsSelfRoute.GET("/", controller.GetSelfAuditLogs)
		}
	}
	cryptoaiRoute := apiRouter.Group("/")
	// cryptoaiRoute.GET("/pay/crypt/get_qrcode", middleware.UserAuth(), middleware.GlobalAPIRateLimit(), controller.GetQrcode)
	cryptoaiRoute.GET("/pay/get_qrcode", middleware.UserAuth(), middleware.GlobalAPIRateLimit(), controller.GetQrcode)
	cryptoaiRoute.GET("/pay/get_channel", middleware.UserAuth(), middleware.GlobalAPIRateLimit(), controller.GetPayChannel)
	cryptoaiRoute.GET("/crypt/callback", middleware.CryptCallbackAuth(), controller.CryptCallback)

	orderRoute := apiRouter.Group("/order")
	orderRoute.GET("/", middleware.AdminAuth(), controller.GetAllOrders)
	orderRoute.GET("/self", middleware.UserAuth(), controller.GetUserOrders)

	dashboardRoute := apiRouter.Group("/dashboard")
	dashboardRoute.POST("/models/usage", middleware.UserAuth(), controller.GetDashboardModelUsage)
	dashboardRoute.GET("/", middleware.AdminAuth(), controller.GetAdminDashboard)
	dashboardRoute.GET("/graph", middleware.AdminAuth(), controller.GetAllGraph)
	dashboardRoute.GET("/self", middleware.UserAuth(), controller.GetUserDashboard)
	dashboardRoute.GET("/graph/self", middleware.UserAuth(), controller.GetUserGraph)

	mjRoute := apiRouter.Group("/mj")
	mjRoute.GET("/self", middleware.UserAuth(), controller.GetUserMidjourney)
	mjRoute.GET("/", middleware.AdminAuth(), controller.GetAllMidjourney)

	videoRoute := apiRouter.Group("/video")
	videoRoute.GET("/self", middleware.UserAuth(), controller.GetUserVideos)
	videoRoute.GET("/", middleware.AdminAuth(), controller.GetAllVideos)

	imageRoute := apiRouter.Group("/image")
	imageRoute.GET("/self", middleware.UserAuth(), controller.GetUserImages)
	imageRoute.GET("/", middleware.AdminAuth(), controller.GetALLImages)

	chargeRoute := apiRouter.Group("/charge")
	chargeRoute.GET("/get_config", middleware.UserAuth(), middleware.GlobalWebRateLimit(), controller.GetChargeConfigs)
	chargeRoute.POST("/create_order", middleware.UserAuth(), middleware.GlobalWebRateLimit(), controller.CreateChargeOrder)
	chargeRoute.GET("/get_order", middleware.UserAuth(), middleware.GlobalWebRateLimit(), controller.GetUserChargeOrders)
	chargeRoute.POST("/stripe_callback", middleware.GlobalWebRateLimit(), controller.StripeCallback)

	fileRoute := apiRouter.Group("/files")
	{
		fileRoute.POST("/", middleware.UserAuth(), middleware.GlobalWebRateLimit(), controller.UploadFile)
		fileRoute.DELETE("/", middleware.UserAuth(), middleware.GlobalWebRateLimit(), controller.DeletiFile)
	}
}
