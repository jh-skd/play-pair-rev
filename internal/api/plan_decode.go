package api

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/gin-gonic/gin"
)

func decodePlanRequest[T any](
	c *gin.Context,
	deps Dependencies,
	schema *openapi3.Schema,
) (*T, bool) {
	var raw json.RawMessage
	if !decode(c, &raw) {
		return nil, false
	}

	var input *T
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

func planRequestSchema(name string) *openapi3.Schema {
	document, err := generated.GetSwagger()
	if err != nil {
		panic(fmt.Errorf("load plan contract: %w", err))
	}
	ref := document.Components.Schemas[name]
	if ref == nil || ref.Value == nil {
		panic("missing " + name + " contract")
	}
	return ref.Value
}
