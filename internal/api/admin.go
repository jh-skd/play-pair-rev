package api

import (
	"net/http"

	"github.com/Jason-skd/play-pair-rev/internal/admin"
	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/gin-gonic/gin"
)

func registerAdmin(router *gin.Engine, private *gin.RouterGroup, deps Dependencies) {
	if deps.Admins == nil {
		return
	}
	private.GET("/admin/audit", func(c *gin.Context) {
		if !c.MustGet("user").(user.User).IsAdmin() {
			respondError(c, deps, fault.Forbidden)
			return
		}
		events, err := deps.Admins.Events(c.Request.Context())
		if err != nil {
			respondError(c, deps, err)
			return
		}
		result := generated.AdminAuditList{Events: make([]generated.AdminAuditEvent, 0, len(events))}
		for _, event := range events {
			result.Events = append(result.Events, generated.AdminAuditEvent{
				Id: event.ID, ActorId: auditActor(event), Action: event.Action, Target: event.Target,
				Before: auditValues(event.BeforeValue), After: auditValues(event.AfterValue), CreatedAt: event.CreatedAt,
			})
		}
		c.JSON(http.StatusOK, result)
	})
}

var _ = admin.Event{}

func auditValues(values map[string]string) map[string]string {
	if values == nil {
		return map[string]string{}
	}
	return values
}

func auditActor(event admin.Event) string {
	if event.ActorID != "" {
		return event.ActorID
	}
	return event.ActorLabel
}
