// Package sharedplan coordinates access to the current collaborative plan.
package sharedplan

import (
	"context"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
)

type State struct {
	TripID    string
	Revision  int64
	Plan      plan.Draft
	Confirmed []string
	EditorID  string
	UpdatedAt time.Time
}

type Repository interface {
	GetSharedPlan(context.Context, string, string) (State, error)
	ListSharedPlanHistory(context.Context, string, string, int32, int64) ([]State, error)
	// MutateSharedPlan locks the trip, checks revision, and runs mutate
	// before appending a snapshot in the same transaction.
	MutateSharedPlan(
		context.Context,
		string,
		string,
		int64,
		func(*State) error,
	) (State, error)
}

type Service struct {
	repo Repository
}

func New(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Get(
	ctx context.Context, userID, tripID string,
) (State, error) {
	if userID == "" {
		return State{}, fault.Unauthenticated
	}
	if tripID == "" {
		return State{}, fault.Invalid
	}
	return s.repo.GetSharedPlan(ctx, userID, tripID)
}
func (s *Service) History(
	ctx context.Context, userID, tripID string, limit int32, beforeRevision int64,
) ([]State, error) {
	if userID == "" {
		return nil, fault.Unauthenticated
	}
	if tripID == "" || limit < 1 || limit > 50 || beforeRevision < 0 {
		return nil, fault.Invalid
	}
	return s.repo.ListSharedPlanHistory(ctx, userID, tripID, limit, beforeRevision)
}

func (s *Service) Save(
	ctx context.Context,
	userID, tripID string,
	input SaveInput,
) (State, error) {
	if userID == "" {
		return State{}, fault.Unauthenticated
	}
	if tripID == "" || input.Revision < 1 {
		return State{}, fault.Invalid
	}
	if err := validatePlan(input.Plan, input.Confirmed); err != nil {
		return State{}, err
	}

	return s.repo.MutateSharedPlan(
		ctx, userID, tripID, input.Revision,
		func(current *State) error {
			if err := validateExistingConstraints(current.Plan, input.Plan); err != nil {
				return err
			}

			current.Plan = input.Plan
			current.Confirmed = append([]string{}, input.Confirmed...)
			return nil
		},
	)
}
