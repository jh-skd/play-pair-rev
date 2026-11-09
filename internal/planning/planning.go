// Package planning coordinates discussion, draft approval and immutable V1 publication.
package planning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type State struct {
	CanPublish bool        `json:"can_publish"`
	Revision   int64       `json:"revision"`
	Messages   []Message   `json:"messages"`
	Draft      *plan.Draft `json:"draft"`
	Confirmed  []string    `json:"confirmed_todos"`
	Problems   []string    `json:"problems"`
	Published  *Version    `json:"published"`
}
type Version struct {
	Number      int        `json:"number"`
	Draft       plan.Draft `json:"plan"`
	Confirmed   []string   `json:"confirmed_todos"`
	PublisherID string     `json:"publisher_id"`
	PublishedAt time.Time  `json:"published_at"`
}
type Input struct {
	Idea     string      `json:"idea"`
	Messages []Message   `json:"messages"`
	Draft    *plan.Draft `json:"draft"`
}
type Output struct {
	Reply string      `json:"reply"`
	Draft *plan.Draft `json:"draft"`
}
type Generator interface {
	Generate(context.Context, Input) (Output, error)
}

// MutatePlanning serializes updates with idea changes and publication. The callback
// contains business decisions and performs no external I/O while the row is locked.
type Repository interface {
	GetPlanning(context.Context, string, string) (string, State, error)
	MutatePlanning(context.Context, string, string, int64, func(*State) error) (State, error)
}
type Service struct {
	repo      Repository
	generator Generator
	timeout   time.Duration
	active    chan struct{}
	pow       interface {
		Verify(context.Context, pow.Proof, pow.Purpose, string, time.Time) error
		Required(context.Context, pow.Purpose, string) (bool, error)
	}
	quota interface {
		Reserve(context.Context, string, time.Time) (usage.Reservation, error)
		Release(context.Context, string) error
	}
}

func New(repo Repository, generator Generator, timeout time.Duration) *Service {
	return &Service{repo: repo, generator: generator, timeout: timeout, active: make(chan struct{}, 8)}
}

func (s *Service) SetPoW(verifier interface {
	Verify(context.Context, pow.Proof, pow.Purpose, string, time.Time) error
	Required(context.Context, pow.Purpose, string) (bool, error)
}) {
	s.pow = verifier
}

func (s *Service) SetQuota(quota interface {
	Reserve(context.Context, string, time.Time) (usage.Reservation, error)
	Release(context.Context, string) error
}) {
	s.quota = quota
}
func (s *Service) Get(ctx context.Context, owner, id string) (State, error) {
	_, state, err := s.repo.GetPlanning(ctx, owner, id)
	return describe(state), err
}
func describe(state State) State {
	if state.Draft != nil {
		draft := state.Draft.WithTodoStatuses(state.Confirmed)
		state.Draft = &draft
		state.Problems = draft.Problems()
	} else {
		state.Problems = []string{"draft is required"}
	}
	if awaiting(state) {
		state.Problems = append(state.Problems, "latest user input is awaiting an AI response")
	}
	state.CanPublish = state.Published == nil && state.Draft != nil && len(state.Problems) == 0 && state.Draft.ValidateConfirmations(state.Confirmed) == nil && !state.Draft.HasBlockingTodos(state.Confirmed)
	return state
}
func mutable(state *State) error {
	if state.Published != nil {
		return fault.Conflict
	}
	return nil
}
func (s *Service) Discuss(ctx context.Context, owner, id string, revision int64, message string, proof *pow.Proof) (State, error) {
	message = strings.TrimSpace(message)
	if revision < 1 || message == "" || len(message) > 4000 {
		return State{}, fault.Invalid
	}
	select {
	case s.active <- struct{}{}:
		defer func() { <-s.active }()
	default:
		return State{}, fault.RateLimited
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	if s.pow != nil {
		required, err := s.pow.Required(ctx, pow.PurposeAIDiscussion, owner)
		if err != nil {
			return State{}, err
		}
		if required && proof == nil {
			return State{}, fault.PoWRequired
		}
		if proof != nil {
			if err := s.pow.Verify(ctx, *proof, pow.PurposeAIDiscussion, owner, time.Now()); err != nil {
				return State{}, err
			}
		}
	}
	var reservation usage.Reservation
	if s.quota != nil {
		var err error
		reservation, err = s.quota.Reserve(ctx, owner, time.Now())
		if err != nil {
			return State{}, err
		}
	}
	state, err := s.repo.MutatePlanning(ctx, owner, id, revision, func(state *State) error {
		if err := mutable(state); err != nil {
			return err
		}
		if len(state.Messages) >= 80 {
			return fault.Conflict
		}
		state.Messages = append(state.Messages, Message{Role: "user", Content: message})
		state.Confirmed = []string{}
		// A previous draft is not publishable while a new requirement awaits AI processing.
		return nil
	})
	if err != nil {
		if reservation.ID != "" {
			_ = s.quota.Release(ctx, reservation.ID)
		}
		return State{}, err
	}
	idea, _, err := s.repo.GetPlanning(ctx, owner, id)
	if err != nil {
		if reservation.ID != "" {
			_ = s.quota.Release(ctx, reservation.ID)
		}
		return describe(state), err
	}
	if reservation.ID != "" {
		ctx = usage.WithLimits(ctx, reservation.Config.ModelCalls, reservation.Config.SearchCalls)
	}
	output, err := s.generator.Generate(ctx, Input{Idea: idea, Messages: state.Messages, Draft: state.Draft})
	if err != nil {
		return describe(state), err
	}
	if strings.TrimSpace(output.Reply) == "" || len(output.Reply) > 12000 {
		return describe(state), fmt.Errorf("AI reply: %w", fault.Unavailable)
	}
	// Keep the previous draft and the pending user input when generation would
	// discard the plan: its decisions must survive the next discussion attempt.
	if state.Draft != nil && output.Draft == nil {
		return describe(state), fmt.Errorf("AI discarded existing draft: %w", fault.Unavailable)
	}
	if output.Draft != nil {
		output.Draft.RetainTodos(state.Draft)
		if err := output.Draft.ValidateTodos(); err != nil {
			return describe(state), fmt.Errorf("invalid AI todo list: %w", fault.Unavailable)
		}
		normalized := output.Draft.WithTodoStatuses(nil)
		output.Draft = &normalized
	}
	encoded, err := json.Marshal(output)
	if err != nil || len(encoded) > 128<<10 {
		return describe(state), fmt.Errorf("AI output exceeds limit: %w", fault.Unavailable)
	}
	result, err := s.repo.MutatePlanning(ctx, owner, id, state.Revision, func(next *State) error {
		if err := mutable(next); err != nil {
			return err
		}
		next.Messages = append(next.Messages, Message{Role: "assistant", Content: output.Reply})
		next.Draft = output.Draft
		next.Confirmed = []string{}
		return nil
	})
	return describe(result), err
}
func (s *Service) Confirm(ctx context.Context, owner, id string, revision int64, ids []string) (State, error) {
	if revision < 1 || len(ids) > 200 {
		return State{}, fault.Invalid
	}
	result, err := s.repo.MutatePlanning(ctx, owner, id, revision, func(state *State) error {
		if err := mutable(state); err != nil {
			return err
		}
		if state.Draft == nil || awaiting(*state) {
			return fault.Conflict
		}
		if err := state.Draft.ValidateTodos(); err != nil {
			return err
		}
		if err := state.Draft.ValidateConfirmations(ids); err != nil {
			return err
		}
		state.Confirmed = append([]string{}, ids...)
		return nil
	})
	return describe(result), err
}
func awaiting(state State) bool {
	return len(state.Messages) > 0 && state.Messages[len(state.Messages)-1].Role == "user"
}
func (s *Service) Publish(ctx context.Context, owner, id string, revision int64) (State, error) {
	if revision < 1 {
		return State{}, fault.Invalid
	}
	// Repeated publication returns the stored V1 even when the caller's pre-publish revision is stale.
	_, state, err := s.repo.GetPlanning(ctx, owner, id)
	if err != nil {
		return State{}, err
	}
	if state.Published != nil {
		return describe(state), nil
	}
	result, err := s.repo.MutatePlanning(ctx, owner, id, revision, func(state *State) error {
		if state.Published != nil {
			return nil
		}
		if state.Draft == nil || awaiting(*state) {
			return fault.Conflict
		}
		if len(state.Draft.Problems()) != 0 {
			return fault.Invalid
		}
		if err := state.Draft.ValidateConfirmations(state.Confirmed); err != nil {
			return err
		}
		if state.Draft.HasBlockingTodos(state.Confirmed) {
			return fault.Conflict
		}
		state.Published = &Version{Number: 1, Draft: *state.Draft, Confirmed: append([]string{}, state.Confirmed...), PublisherID: owner, PublishedAt: time.Now().UTC()}
		return nil
	})
	if errors.Is(err, fault.Conflict) {
		_, current, getErr := s.repo.GetPlanning(ctx, owner, id)
		if getErr == nil && current.Published != nil {
			return describe(current), nil
		}
	}
	return describe(result), err
}
