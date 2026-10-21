package api

import (
	"net/http"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
	"github.com/gin-gonic/gin"
)

func registerUsage(private *gin.RouterGroup, deps Dependencies) {
	if deps.Usage == nil {
		return
	}
	private.GET("/admin/ai-config", func(c *gin.Context) {
		if !adminUser(c, deps) {
			return
		}
		cfg, err := deps.Usage.Config(c.Request.Context())
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, contractUsageConfig(cfg))
	})
	private.PUT("/admin/ai-config", func(c *gin.Context) {
		if !adminUser(c, deps) {
			return
		}
		var input generated.UpdateAIConfigRequest
		if !decode(c, &input) {
			return
		}
		cfg := usage.Config{
			AIEnabled: input.AiEnabled, AccountDaily: int(input.AccountDaily), GlobalDaily: int(input.GlobalDaily),
			ModelCalls: int(input.ModelCalls), SearchCalls: int(input.SearchCalls),
			PoWMode: string(input.PowMode), PoWDifficultyBits: int(input.PowDifficultyBits),
		}
		updated, err := deps.Usage.UpdateConfig(c.Request.Context(), owner(c), cfg)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, contractUsageConfig(updated))
	})
}

func contractUsageConfig(cfg usage.Config) generated.AIConfig {
	return generated.AIConfig{
		AiEnabled: cfg.AIEnabled, AccountDaily: cfg.AccountDaily, GlobalDaily: cfg.GlobalDaily,
		ModelCalls: cfg.ModelCalls, SearchCalls: cfg.SearchCalls,
		PowMode: generated.AIConfigPowMode(cfg.PoWMode), PowDifficultyBits: cfg.PoWDifficultyBits,
	}
}
