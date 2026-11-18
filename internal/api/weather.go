package api

import (
	"strconv"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/gin-gonic/gin"
)

func registerWeather(private *gin.RouterGroup, deps Dependencies) {
	if deps.Weather == nil {
		return
	}
	private.GET("/weather/history", func(c *gin.Context) {
		if deps.RateWindows != nil {
			if err := deps.RateWindows.Take(c.Request.Context(), "weather", owner(c), time.Now(), 10); err != nil {
				respondError(c, deps, err)
				return
			}
		}
		forecast, err := deps.Weather.History(c.Request.Context(), c.Query("query"), c.Query("start_date"), c.Query("end_date"))
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractWeather(forecast))
	})
	private.GET("/weather", func(c *gin.Context) {
		if deps.RateWindows != nil {
			if err := deps.RateWindows.Take(c.Request.Context(), "weather", owner(c), time.Now(), 10); err != nil {
				respondError(c, deps, err)
				return
			}
		}
		days := 3
		if raw := strings.TrimSpace(c.Query("days")); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil {
				respondError(c, deps, fault.Invalid)
				return
			}
			days = value
		}
		forecast, err := deps.Weather.Forecast(c.Request.Context(), c.Query("query"), days)
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.JSON(200, contractWeather(forecast))
	})
}
