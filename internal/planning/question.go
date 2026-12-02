package planning

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// Question belongs to its assistant message, so reloads retain both the question
// and the subsequent answer without a separate conversation state machine.
type Question struct {
	Kind    string   `json:"kind"`
	Field   string   `json:"field"`
	Title   string   `json:"title"`
	Options []Option `json:"options"`
}

type Option struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// The service owns the final escape option; a model cannot omit or rename it.
func prepareQuestion(q *Question) error {
	if q == nil {
		return nil
	}
	switch q.Kind {
	case "single", "multiple", "date_range", "confirm":
	default:
		return errors.New("unknown question kind")
	}
	switch q.Field {
	case "dates", "duration", "participants", "destinations", "origin", "budget", "interests", "confirmation":
	default:
		return errors.New("unknown question field")
	}
	if (q.Kind == "date_range") != (q.Field == "dates") || (q.Kind == "confirm") != (q.Field == "confirmation") {
		return errors.New("question kind and field mismatch")
	}
	if strings.TrimSpace(q.Title) == "" || utf8.RuneCountInString(q.Title) > 200 || len(q.Options) > 8 {
		return errors.New("invalid question bounds")
	}
	options := make([]Option, 0, len(q.Options)+1)
	seen := map[string]bool{}
	for _, option := range q.Options {
		if option.Value == "__recommend__" {
			continue
		}
		if strings.TrimSpace(option.Label) == "" || strings.TrimSpace(option.Value) == "" || utf8.RuneCountInString(option.Label) > 120 || len(option.Value) > 300 || seen[option.Value] {
			return errors.New("invalid question option")
		}
		seen[option.Value] = true
		options = append(options, option)
	}
	if len(options) == 0 {
		return errors.New("empty question options")
	}
	q.Options = append(options, Option{Label: "Recommend an option for me", Value: "__recommend__"})
	return nil
}
