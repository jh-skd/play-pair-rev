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
	Role     string    `json:"role"`
	Content  string    `json:"content"`
	Question *Question `json:"question,omitempty"`
}
type State struct {
	Revision  int64       `json:"revision"`
	Messages  []Message   `json:"messages"`
	Draft     *plan.Draft `json:"draft"`
	Confirmed []string    `json:"confirmed_assumptions"`
	Problems  []string    `json:"problems"`
	Published *Version    `json:"published"`
}
type Version struct {
	Number      int        `json:"number"`
	Draft       plan.Draft `json:"plan"`
	Confirmed   []string   `json:"confirmed_assumptions"`
	PublisherID string     `json:"publisher_id"`
	PublishedAt time.Time  `json:"published_at"`
}
type Input struct {
	Today    string      `json:"today"`
	Idea     string      `json:"idea"`
	Messages []Message   `json:"messages"`
	Draft    *plan.Draft `json:"draft"`
}
type Output struct {
	Reply    string      `json:"reply"`
	Draft    *plan.Draft `json:"draft"`
	Question *Question   `json:"question,omitempty"`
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
	// Stored drafts predate current normalization rules; repair them for display
	// and let Publish persist the repaired draft when the user publishes.
	if state.Draft != nil {
		state.Draft.Normalize()
	}
	return describe(state), err
}
func describe(state State) State {
	if state.Draft != nil {
		state.Problems = state.Draft.Problems()
	} else {
		state.Problems = []string{"draft is required"}
	}
	if awaiting(state) {
		state.Problems = append(state.Problems, "latest user input is awaiting an AI response")
	}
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
	if state.Draft != nil {
		state.Draft.Normalize()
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
	output, err := s.generator.Generate(ctx, Input{Today: time.Now().UTC().Format("2006-01-02"), Idea: idea, Messages: state.Messages, Draft: state.Draft})
	if err != nil {
		return describe(state), err
	}
	if strings.TrimSpace(output.Reply) == "" || len(output.Reply) > 12000 {
		return describe(state), fmt.Errorf("AI reply: %w", fault.Unavailable)
	}
	if err := prepareQuestion(output.Question); err != nil || (output.Question != nil && output.Draft != nil) {
		return describe(state), fmt.Errorf("invalid guidance question: %w", fault.Unavailable)
	}
	encoded, err := json.Marshal(output)
	if err != nil || len(encoded) > 128<<10 {
		return describe(state), fmt.Errorf("AI output exceeds limit: %w", fault.Unavailable)
	}
	if output.Draft != nil {
		output.Draft.Normalize()
	}
	result, err := s.repo.MutatePlanning(ctx, owner, id, state.Revision, func(next *State) error {
		if err := mutable(next); err != nil {
			return err
		}
		next.Messages = append(next.Messages, Message{Role: "assistant", Content: output.Reply, Question: output.Question})
		next.Draft = output.Draft
		next.Confirmed = []string{}
		return nil
	})
	return describe(result), err
}
func (s *Service) Confirm(ctx context.Context, owner, id string, revision int64, ids []string) (State, error) {
	if revision < 1 || len(ids) > 100 {
		return State{}, fault.Invalid
	}
	result, err := s.repo.MutatePlanning(ctx, owner, id, revision, func(state *State) error {
		if err := mutable(state); err != nil {
			return err
		}
		if state.Draft == nil || awaiting(*state) {
			return fault.Conflict
		}
		available := map[string]bool{}
		for _, a := range state.Draft.Assumptions {
			available[a.ID] = true
		}
		seen := map[string]bool{}
		for _, id := range ids {
			if !available[id] || seen[id] {
				return fault.Invalid
			}
			seen[id] = true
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
		state.Draft.Normalize()
		if len(state.Draft.Problems()) != 0 {
			return fault.Invalid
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
