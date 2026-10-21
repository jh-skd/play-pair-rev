package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/gin-gonic/gin"
)

func registerPoW(router *gin.Engine, private *gin.RouterGroup, deps Dependencies) {
	if deps.PoW == nil {
		return
	}
	router.POST("/pow/challenges", func(c *gin.Context) {
		var input generated.PoWChallengeRequest
		if !decode(c, &input) {
			return
		}
		userID := ""
		if input.Purpose == generated.PoWChallengeRequestPurposeAiDiscussion {
			parts := strings.Fields(c.GetHeader("Authorization"))
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
				respondError(c, deps, fault.Unauthenticated)
				return
			}
			u, err := deps.Users.Authenticate(c.Request.Context(), parts[1])
			if err != nil {
				respondError(c, deps, err)
				return
			}
			userID = u.ID
		}
		challenge, err := deps.PoW.Challenge(c.Request.Context(), pow.Purpose(input.Purpose), userID, time.Now())
		if err != nil {
			respondError(c, deps, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusCreated, contractPoWChallenge(challenge))
	})
	_ = private
}

func contractPoWChallenge(challenge pow.Challenge) generated.PoWChallenge {
	return generated.PoWChallenge{Nonce: challenge.Nonce, Purpose: generated.PoWChallengePurpose(challenge.Purpose), Difficulty: challenge.Difficulty, ExpiresAt: challenge.ExpiresAt}
}

func verifyRegistrationProof(c *gin.Context, deps Dependencies, input generated.RegisterRequest) bool {
	if deps.PoW == nil {
		return true
	}
	if input.Pow == nil {
		respondError(c, deps, fault.PoWRequired)
		return false
	}
	if err := deps.PoW.Verify(c.Request.Context(), pow.Proof{Nonce: input.Pow.Nonce, Solution: input.Pow.Solution}, pow.PurposeRegistration, "", time.Now()); err != nil {
		respondError(c, deps, err)
		return false
	}
	return true
}

var _ = user.RoleMember
