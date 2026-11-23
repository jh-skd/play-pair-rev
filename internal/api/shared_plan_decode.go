package api

import (
	"bytes"
	"encoding/json"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/gin-gonic/gin"
)

func decodeSharedPlanRequest(
	c *gin.Context,
	deps Dependencies,
	schema *openapi3.Schema,
) (*generated.SaveSharedPlanRequest, bool) {
	var raw json.RawMessage
	if !decode(c, &raw) {
		return nil, false
	}

	var input *generated.SaveSharedPlanRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&input)

	var value any
	if err == nil {
		err = json.Unmarshal(raw, &value)
	}
	if err != nil {
		c.AbortWithStatusJSON(400, generated.ErrorResponse{
			Error: generated.ErrorResponseError("invalid_json"),
		})
		return nil, false
	}

	if err := schema.VisitJSON(value); err != nil {
		respondError(c, deps, fault.Invalid)
		return nil, false
	}
	return input, true
}
