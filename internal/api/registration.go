package api

import (
	"net/http"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/registration"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/gin-gonic/gin"
)

func registerRegistrationCodes(private *gin.RouterGroup, deps Dependencies) {
	if deps.Registration == nil {
		return
	}
	private.POST("/admin/registration-codes", func(c *gin.Context) {
		if !adminUser(c, deps) {
			return
		}
		created, err := deps.Registration.Create(c.Request.Context(), owner(c), time.Now().UTC())
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusCreated, generated.RegistrationCodeCreated{
			Id: created.ID, Plaintext: created.Plaintext, State: generated.RegistrationCodeState(created.State),
			CreatedBy: created.CreatedBy, CreatedAt: created.CreatedAt, ExpiresAt: created.ExpiresAt,
		})
	})
	private.GET("/admin/registration-codes", func(c *gin.Context) {
		if !adminUser(c, deps) {
			return
		}
		codes, err := deps.Registration.List(c.Request.Context())
		if err != nil {
			respondError(c, deps, err)
			return
		}
		result := generated.RegistrationCodeList{Codes: make([]generated.RegistrationCode, 0, len(codes))}
		for _, code := range codes {
			result.Codes = append(result.Codes, contractRegistrationCode(code))
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, result)
	})
	private.DELETE("/admin/registration-codes/:id", func(c *gin.Context) {
		if !adminUser(c, deps) {
			return
		}
		if err := deps.Registration.Revoke(c.Request.Context(), c.Param("id"), time.Now().UTC()); err != nil {
			respondError(c, deps, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
}

func adminUser(c *gin.Context, deps Dependencies) bool {
	if !c.MustGet("user").(user.User).IsAdmin() {
		respondError(c, deps, fault.Forbidden)
		return false
	}
	return true
}

func contractRegistrationCode(code registration.Code) generated.RegistrationCode {
	result := generated.RegistrationCode{
		Id: code.ID, State: generated.RegistrationCodeState(code.State), CreatedBy: code.CreatedBy,
		CreatedAt: code.CreatedAt, ExpiresAt: code.ExpiresAt,
	}
	if code.UsedBy != "" {
		result.UsedBy = &code.UsedBy
	}
	return result
}
