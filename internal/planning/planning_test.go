package planning

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/pow"
	"github.com/Jason-skd/play-pair-rev/internal/usage"
)

type memoryRepo struct {
	mu    sync.Mutex
	state State
}

func clone(s State) State {
	data, _ := json.Marshal(s)
	var copy State
	_ = json.Unmarshal(data, &copy)
	return copy
}
func (r *memoryRepo) GetPlanning(_ context.Context, owner, id string) (string, State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if owner != "owner" || id != "trip" {
		return "", State{}, fault.NotFound
	}
	return "idea", clone(r.state), nil
}
func (r *memoryRepo) MutatePlanning(ctx context.Context, owner, id string, rev int64, f func(*State) error) (State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return State{}, err
	}
	if owner != "owner" || id != "trip" {
		return State{}, fault.NotFound
	}
	if rev != r.state.Revision {
		return State{}, fault.Conflict
	}
	next := clone(r.state)
	if err := f(&next); err != nil {
		return State{}, err
	}
	next.Revision++
	r.state = next
	return clone(next), nil
}

type quotaStub struct {
	reserveErr error
	releaseErr error
	reserved   int
	released   int
	config     usage.Config
}

func (q *quotaStub) Reserve(context.Context, string, time.Time) (usage.Reservation, error) {
	q.reserved++
	if q.reserveErr != nil {
		return usage.Reservation{}, q.reserveErr
	}
	return usage.Reservation{ID: "reservation", Config: q.config}, nil
}
func (q *quotaStub) Release(context.Context, string) error        { q.released++; return q.releaseErr }
func (q *quotaStub) Config(context.Context) (usage.Config, error) { return q.config, nil }

type generatorFunc func(context.Context, Input) (Output, error)

func (f generatorFunc) Generate(ctx context.Context, in Input) (Output, error) { return f(ctx, in) }
func draft(t *testing.T) *plan.Draft {
	t.Helper()
	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var d plan.Draft
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	return &d
}
func TestDiscussionConfirmationPublication(t *testing.T) {
	r := &memoryRepo{state: State{Revision: 1}}
	s := New(r, generatorFunc(func(_ context.Context, in Input) (Output, error) {
		if len(in.Messages) != 1 || in.Messages[0].Role != "user" {
			t.Fatal(in)
		}
		return Output{Reply: "请确认预算", Draft: draft(t)}, nil
	}), time.Second)
	state, err := s.Discuss(t.Context(), "owner", "trip", 1, "去杭州", nil)
	if err != nil || state.Revision != 3 || len(state.Problems) != 0 {
		t.Fatalf("%+v %v", state, err)
	}
	if _, err := s.Publish(t.Context(), "owner", "trip", 3); !errors.Is(err, fault.Conflict) {
		t.Fatal(err)
	}
	if _, err := s.Confirm(t.Context(), "owner", "trip", 3, []string{"unknown"}); !errors.Is(err, fault.Invalid) {
		t.Fatal(err)
	}
	state, err = s.Confirm(t.Context(), "owner", "trip", 3, []string{"budget"})
	if err != nil {
		t.Fatal(err)
	}
	state, err = s.Publish(t.Context(), "owner", "trip", state.Revision)
	if err != nil || state.Published == nil {
		t.Fatalf("%+v %v", state, err)
	}
	again, err := s.Publish(t.Context(), "owner", "trip", 1)
	if err != nil || !again.Published.PublishedAt.Equal(state.Published.PublishedAt) {
		t.Fatal(err)
	}
	if _, err := s.Discuss(t.Context(), "owner", "trip", state.Revision, "改一下", nil); !errors.Is(err, fault.Conflict) {
		t.Fatal(err)
	}
	if _, err := s.Get(t.Context(), "other", "trip"); !errors.Is(err, fault.NotFound) {
		t.Fatal(err)
	}
}
func TestFailedGenerationKeepsInputAndBlocksPublication(t *testing.T) {
	r := &memoryRepo{state: State{Revision: 1, Draft: draft(t), Confirmed: []string{"budget"}}}
	s := New(r, generatorFunc(func(context.Context, Input) (Output, error) { return Output{}, fault.Unavailable }), time.Second)
	failed, err := s.Discuss(t.Context(), "owner", "trip", 1, "换日期", nil)
	if !errors.Is(err, fault.Unavailable) || failed.Revision != 2 {
		t.Fatal(err)
	}
	state, _ := s.Get(t.Context(), "owner", "trip")
	if len(state.Messages) != 1 || state.Revision != 2 || len(state.Confirmed) != 0 {
		t.Fatal(state)
	}
	if _, err := s.Publish(t.Context(), "owner", "trip", 2); !errors.Is(err, fault.Conflict) {
		t.Fatal(err)
	}
}
func TestLateGenerationCannotOverwriteNewInput(t *testing.T) {
	r := &memoryRepo{state: State{Revision: 1}}
	entered := make(chan struct{})
	release := make(chan struct{})
	s := New(r, generatorFunc(func(ctx context.Context, _ Input) (Output, error) {
		close(entered)
		select {
		case <-release:
			return Output{Reply: "old", Draft: draft(t)}, nil
		case <-ctx.Done():
			return Output{}, ctx.Err()
		}
	}), time.Second)
	done := make(chan error, 1)
	go func() { _, err := s.Discuss(t.Context(), "owner", "trip", 1, "old", nil); done <- err }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("generation did not start")
	}
	_, err := r.MutatePlanning(t.Context(), "owner", "trip", 2, func(state *State) error {
		state.Messages = append(state.Messages, Message{Role: "user", Content: "new"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	close(release)
	select {
	case err := <-done:
		if !errors.Is(err, fault.Conflict) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("generation did not finish")
	}
	state, _ := s.Get(t.Context(), "owner", "trip")
	if state.Draft != nil || state.Messages[len(state.Messages)-1].Content != "new" {
		t.Fatal(state)
	}
}

func TestDiscussionReservesQuotaBeforeSavingInput(t *testing.T) {
	r := &memoryRepo{state: State{Revision: 1}}
	q := &quotaStub{reserveErr: fault.QuotaExceeded}
	s := New(r, generatorFunc(func(context.Context, Input) (Output, error) { t.Fatal("provider called"); return Output{}, nil }), time.Second)
	s.SetQuota(q)
	if _, err := s.Discuss(t.Context(), "owner", "trip", 1, "quota", nil); !errors.Is(err, fault.QuotaExceeded) {
		t.Fatal(err)
	}
	_, state, _ := r.GetPlanning(t.Context(), "owner", "trip")
	if state.Revision != 1 || len(state.Messages) != 0 {
		t.Fatalf("quota failure changed input: %+v", state)
	}
	q.reserveErr = fault.Disabled
	if _, err := s.Discuss(t.Context(), "owner", "trip", 1, "disabled", nil); !errors.Is(err, fault.Disabled) {
		t.Fatal(err)
	}
}

func TestDiscussionRetainsQuotaAfterProviderFailure(t *testing.T) {
	r := &memoryRepo{state: State{Revision: 1}}
	q := &quotaStub{}
	s := New(r, generatorFunc(func(context.Context, Input) (Output, error) { return Output{}, fault.Unavailable }), time.Second)
	s.SetQuota(q)
	state, err := s.Discuss(t.Context(), "owner", "trip", 1, "provider failure", nil)
	if !errors.Is(err, fault.Unavailable) || state.Revision != 2 || q.reserved != 1 || q.released != 0 {
		t.Fatalf("state %+v err %v reserved=%d released=%d", state, err, q.reserved, q.released)
	}
}

func TestDiscussionReleasesQuotaWhenInputCannotBeSaved(t *testing.T) {
	r := &memoryRepo{state: State{Revision: 1}}
	q := &quotaStub{}
	s := New(r, generatorFunc(func(context.Context, Input) (Output, error) { t.Fatal("provider called"); return Output{}, nil }), time.Second)
	s.SetQuota(q)
	if _, err := s.Discuss(t.Context(), "owner", "trip", 99, "stale", nil); !errors.Is(err, fault.Conflict) {
		t.Fatal(err)
	}
	if q.reserved != 1 || q.released != 1 {
		t.Fatalf("reserved=%d released=%d", q.reserved, q.released)
	}
}

type powStub struct{ verifyErr, requiredErr error }

func (p *powStub) Verify(context.Context, pow.Proof, pow.Purpose, string, time.Time) error {
	return p.verifyErr
}
func (p *powStub) Required(context.Context, pow.Purpose, string) (bool, error) {
	return p.requiredErr == nil, p.requiredErr
}

func TestInvalidProofRejectedBeforeQuotaAndInput(t *testing.T) {
	r := &memoryRepo{state: State{Revision: 1}}
	q := &quotaStub{}
	p := &powStub{verifyErr: fault.PoWInvalid}
	s := New(r, generatorFunc(func(context.Context, Input) (Output, error) { t.Fatal("provider called"); return Output{}, nil }), time.Second)
	s.SetQuota(q)
	s.SetPoW(p)
	if _, err := s.Discuss(t.Context(), "owner", "trip", 1, "x", &pow.Proof{Nonce: "n", Solution: "s"}); !errors.Is(err, fault.PoWInvalid) {
		t.Fatal(err)
	}
	if q.reserved != 0 {
		t.Fatalf("quota reserved=%d", q.reserved)
	}
	_, state, _ := r.GetPlanning(t.Context(), "owner", "trip")
	if state.Revision != 1 || len(state.Messages) != 0 {
		t.Fatalf("input changed: %+v", state)
	}
}

func TestTodoCompletionAndPublication(t *testing.T) {
	initial := draft(t)
	initial.Todos = append(initial.Todos, plan.Todo{ID: "departure", Kind: plan.InformationTodo, Subject: plan.TransportSubject, Title: "补充出发站", Status: plan.TodoPending, BlocksPublish: true})
	r := &memoryRepo{state: State{Revision: 1, Draft: initial}}
	s := New(r, generatorFunc(func(_ context.Context, in Input) (Output, error) {
		next := *in.Draft
		next.Todos = append([]plan.Todo{}, in.Draft.Todos...)
		next.Todos[0].Status = plan.TodoResolved // Must not grant approval.
		next.Todos[1].Status = plan.TodoResolved
		next.Activities[0].Transport = "从龙华站乘坐地铁出发"
		return Output{Reply: "已更新交通安排，请确认预算", Draft: &next}, nil
	}), time.Second)
	state, err := s.Get(t.Context(), "owner", "trip")
	if err != nil || state.CanPublish || len(state.Problems) != 0 {
		t.Fatalf("%+v %v", state, err)
	}
	if _, err := s.Confirm(t.Context(), "owner", "trip", 1, []string{"departure"}); !errors.Is(err, fault.Invalid) {
		t.Fatalf("information checkbox accepted: %v", err)
	}
	state, err = s.Confirm(t.Context(), "owner", "trip", 1, []string{"budget"})
	if err != nil || state.CanPublish || state.Draft.Todos[0].Status != plan.TodoResolved {
		t.Fatalf("%+v %v", state, err)
	}
	if _, err := s.Publish(t.Context(), "owner", "trip", state.Revision); !errors.Is(err, fault.Conflict) {
		t.Fatalf("published unresolved information: %v", err)
	}
	state, err = s.Discuss(t.Context(), "owner", "trip", state.Revision, "从龙华站出发", nil)
	if err != nil || state.CanPublish || state.Draft.Todos[0].Status != plan.TodoPending || state.Draft.Todos[1].Status != plan.TodoResolved {
		t.Fatalf("%+v %v", state, err)
	}
	state, err = s.Confirm(t.Context(), "owner", "trip", state.Revision, []string{"budget"})
	if err != nil || !state.CanPublish {
		t.Fatalf("%+v %v", state, err)
	}
	state, err = s.Publish(t.Context(), "owner", "trip", state.Revision)
	if err != nil || state.Published == nil || state.CanPublish {
		t.Fatalf("%+v %v", state, err)
	}
}

func TestDiscussionRejectsNullDraftWithoutLosingTodos(t *testing.T) {
	initial := draft(t)
	for _, status := range []plan.TodoStatus{plan.TodoPending, plan.TodoResolved, plan.TodoCancelled} {
		initial.Todos = append(initial.Todos, plan.Todo{ID: string(status), Kind: plan.InformationTodo, Subject: plan.TransportSubject, Title: "补充交通信息", Status: status, BlocksPublish: true})
	}
	r := &memoryRepo{state: State{Revision: 1, Draft: initial, Confirmed: []string{"budget"}}}
	calls := 0
	s := New(r, generatorFunc(func(_ context.Context, in Input) (Output, error) {
		calls++
		if calls == 1 {
			return Output{Reply: "请补充出发站"}, nil
		}
		if in.Draft == nil || !reflect.DeepEqual(in.Draft.Todos, initial.Todos) {
			t.Fatal("next discussion lost previous todos")
		}
		next := draft(t)
		next.Todos = []plan.Todo{}
		return Output{Reply: "已更新计划", Draft: next}, nil
	}), time.Second)
	state, err := s.Discuss(t.Context(), "owner", "trip", 1, "调整交通", nil)
	if !errors.Is(err, fault.Unavailable) || state.Draft == nil || !reflect.DeepEqual(state.Draft.Todos, initial.Todos) {
		t.Fatalf("null response lost draft or succeeded: %+v %v", state, err)
	}
	if state.CanPublish || len(state.Confirmed) != 0 || !awaiting(state) {
		t.Fatalf("failed response accepted latest input: %+v", state)
	}
	if _, err := s.Publish(t.Context(), "owner", "trip", state.Revision); !errors.Is(err, fault.Conflict) {
		t.Fatalf("published after null response: %v", err)
	}
	state, err = s.Discuss(t.Context(), "owner", "trip", state.Revision, "从龙华站出发", nil)
	if err != nil || state.Draft == nil || !reflect.DeepEqual(state.Draft.Todos, initial.Todos) || state.CanPublish {
		t.Fatalf("subsequent draft lost omitted todos: %+v %v", state, err)
	}
}

func TestOptionalTodosDoNotBypassIntegrityChecks(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		d := draft(t)
		d.Todos[0].BlocksPublish = false
		if invalid {
			d.Budget.TotalMinor++
		}
		r := &memoryRepo{state: State{Revision: 1, Draft: d}}
		s := New(r, nil, time.Second)
		state, err := s.Get(t.Context(), "owner", "trip")
		if err != nil || state.CanPublish == invalid {
			t.Fatalf("invalid=%v state=%+v err=%v", invalid, state, err)
		}
		_, err = s.Publish(t.Context(), "owner", "trip", 1)
		if invalid && !errors.Is(err, fault.Invalid) || !invalid && err != nil {
			t.Fatalf("invalid=%v err=%v", invalid, err)
		}
	}
}
