package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Jason-skd/play-pair-rev/internal/api/generated"
	"github.com/Jason-skd/play-pair-rev/internal/fault"
	"github.com/Jason-skd/play-pair-rev/internal/plan"
	"github.com/Jason-skd/play-pair-rev/internal/planning"
	"github.com/Jason-skd/play-pair-rev/internal/sharedplan"
	"github.com/Jason-skd/play-pair-rev/internal/user"
	"github.com/gin-gonic/gin"
)

func loadBenchPlanDraft(tb testing.TB) plan.Draft {
	tb.Helper()
	data, err := os.ReadFile("../plan/testdata/daytrip.json")
	if err != nil {
		tb.Fatal(err)
	}
	var draft plan.Draft
	if err := json.Unmarshal(data, &draft); err != nil {
		tb.Fatal(err)
	}
	return draft
}

func clonePlanningState(s planning.State) planning.State {
	data, _ := json.Marshal(s)
	var copyState planning.State
	_ = json.Unmarshal(data, &copyState)
	return copyState
}

type memoryPlanningRepo struct {
	mu     sync.Mutex
	states map[string]planning.State
}

func newMemoryPlanningRepo(tripIDs []string) *memoryPlanningRepo {
	states := make(map[string]planning.State, len(tripIDs))
	for _, id := range tripIDs {
		states[id] = planning.State{Revision: 1}
	}
	return &memoryPlanningRepo{states: states}
}

func (r *memoryPlanningRepo) GetPlanning(_ context.Context, owner, id string) (string, planning.State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if owner != "owner" {
		return "", planning.State{}, fault.NotFound
	}
	state, ok := r.states[id]
	if !ok {
		return "", planning.State{}, fault.NotFound
	}
	return "杭州一日游", clonePlanningState(state), nil
}

func (r *memoryPlanningRepo) MutatePlanning(
	ctx context.Context, owner, id string, rev int64, fn func(*planning.State) error,
) (planning.State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return planning.State{}, err
	}
	if owner != "owner" {
		return planning.State{}, fault.NotFound
	}
	state, ok := r.states[id]
	if !ok {
		return planning.State{}, fault.NotFound
	}
	if state.Revision != rev {
		return planning.State{}, fault.Conflict
	}
	next := clonePlanningState(state)
	if err := fn(&next); err != nil {
		return planning.State{}, err
	}
	next.Revision++
	r.states[id] = next
	return clonePlanningState(next), nil
}

type gatedGenerator struct {
	draft       plan.Draft
	enteredGoal int32
	current     atomic.Int32
	maxSeen     atomic.Int32
	entered     atomic.Int32
	readyOnce   sync.Once
	readyCh     chan struct{}
	releaseCh   chan struct{}
}

func (g *gatedGenerator) Generate(ctx context.Context, _ planning.Input) (planning.Output, error) {
	cur := g.current.Add(1)
	defer g.current.Add(-1)

	for {
		prev := g.maxSeen.Load()
		if cur <= prev || g.maxSeen.CompareAndSwap(prev, cur) {
			break
		}
	}

	if g.entered.Add(1) >= g.enteredGoal {
		g.readyOnce.Do(func() {
			close(g.readyCh)
		})
	}

	select {
	case <-g.releaseCh:
	case <-ctx.Done():
		return planning.Output{}, ctx.Err()
	}

	draftCopy := clonePlanDraft(g.draft)
	return planning.Output{Reply: "已生成可执行方案", Draft: &draftCopy}, nil
}

type loginUsers struct {
	testUsers
	calls atomic.Int32
}

func (u *loginUsers) Login(_ context.Context, email, _ string) (user.Session, error) {
	u.calls.Add(1)
	return user.Session{
		Token: "session-token",
		User:  user.User{ID: "owner", Email: email, Role: user.RoleMember},
	}, nil
}

type memorySharedPlanRepo struct {
	mu           sync.Mutex
	current      sharedplan.State
	history      map[int64]sharedplan.State
	requirements []plan.MemberRequirement
}

func newMemorySharedPlanRepo(tripID string, initial plan.Draft) *memorySharedPlanRepo {
	state := sharedplan.State{
		TripID:    tripID,
		Revision:  1,
		Plan:      clonePlanDraft(initial),
		Confirmed: []string{"budget"},
		EditorID:  "owner",
		UpdatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}
	return &memorySharedPlanRepo{
		current: state,
		history: map[int64]sharedplan.State{1: cloneSharedState(state)},
	}
}

func clonePlanDraft(d plan.Draft) plan.Draft {
	data, _ := json.Marshal(d)
	var out plan.Draft
	_ = json.Unmarshal(data, &out)
	return out
}

func cloneSharedState(s sharedplan.State) sharedplan.State {
	out := s
	out.Plan = clonePlanDraft(s.Plan)
	out.Confirmed = append([]string{}, s.Confirmed...)
	return out
}

func (r *memorySharedPlanRepo) GetSharedPlan(_ context.Context, userID, tripID string) (sharedplan.State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if userID != "owner" || tripID != r.current.TripID {
		return sharedplan.State{}, fault.NotFound
	}
	return cloneSharedState(r.current), nil
}

func (r *memorySharedPlanRepo) GetSharedPlanRevision(
	_ context.Context, userID, tripID string, revision int64,
) (sharedplan.State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if userID != "owner" || tripID != r.current.TripID {
		return sharedplan.State{}, fault.NotFound
	}
	state, ok := r.history[revision]
	if !ok {
		return sharedplan.State{}, fault.NotFound
	}
	return cloneSharedState(state), nil
}

func (r *memorySharedPlanRepo) ListSharedPlanHistory(
	_ context.Context, userID, tripID string, limit int32, beforeRevision int64,
) ([]sharedplan.State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if userID != "owner" || tripID != r.current.TripID {
		return nil, fault.NotFound
	}
	out := make([]sharedplan.State, 0, limit)
	for rev := r.current.Revision; rev >= 1 && int32(len(out)) < limit; rev-- {
		if beforeRevision > 0 && rev >= beforeRevision {
			continue
		}
		if s, ok := r.history[rev]; ok {
			out = append(out, cloneSharedState(s))
		}
	}
	return out, nil
}

func (r *memorySharedPlanRepo) MutateSharedPlan(
	ctx context.Context,
	userID, tripID string,
	revision int64,
	mutate func(*sharedplan.State, []plan.MemberRequirement) error,
) (sharedplan.State, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return sharedplan.State{}, err
	}
	if userID != "owner" || tripID != r.current.TripID {
		return sharedplan.State{}, fault.NotFound
	}
	if r.current.Revision != revision {
		return sharedplan.State{}, fault.Conflict
	}
	next := cloneSharedState(r.current)
	if err := mutate(&next, r.requirements); err != nil {
		return sharedplan.State{}, err
	}
	next.Revision++
	next.EditorID = userID
	next.UpdatedAt = next.UpdatedAt.Add(time.Second)
	r.current = next
	r.history[next.Revision] = cloneSharedState(next)
	return cloneSharedState(next), nil
}

func TestFailSoftAISemaphoreSaturation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const slots = 8
	const totalRequests = 20

	tripIDs := make([]string, totalRequests+1)
	for i := range tripIDs {
		tripIDs[i] = fmt.Sprintf("trip-%02d", i)
	}

	repo := newMemoryPlanningRepo(tripIDs)
	gen := &gatedGenerator{
		draft:       loadBenchPlanDraft(t),
		enteredGoal: slots,
		readyCh:     make(chan struct{}),
		releaseCh:   make(chan struct{}),
	}
	svc := planning.New(repo, gen, 5*time.Second)
	handler := New(Dependencies{
		Users:    &testUsers{},
		Trips:    testTrips{},
		Planning: svc,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	doDiscuss := func(tripID string) int {
		req := httptest.NewRequest(
			http.MethodPost,
			"/trips/"+tripID+"/messages",
			strings.NewReader(`{"revision":1,"message":"请优化一日行程"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer valid")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}

	inFlightCodes := make([]int, slots)
	var inFlightWG sync.WaitGroup
	for i := 0; i < slots; i++ {
		inFlightWG.Add(1)
		go func(idx int) {
			defer inFlightWG.Done()
			inFlightCodes[idx] = doDiscuss(tripIDs[idx])
		}(i)
	}

	select {
	case <-gen.readyCh:
	case <-time.After(5 * time.Second):
		close(gen.releaseCh)
		t.Fatal("timed out waiting for 8 AI workers to enter semaphore")
	}

	excessCodes := make([]int, totalRequests-slots)
	var excessWG sync.WaitGroup
	for i := slots; i < totalRequests; i++ {
		excessWG.Add(1)
		go func(idx int) {
			defer excessWG.Done()
			excessCodes[idx-slots] = doDiscuss(tripIDs[idx])
		}(i)
	}
	excessWG.Wait()

	for i, code := range excessCodes {
		if code != http.StatusTooManyRequests {
			close(gen.releaseCh)
			t.Fatalf("excess request %d returned %d; want 429", i, code)
		}
		_, st, err := repo.GetPlanning(context.Background(), "owner", tripIDs[slots+i])
		if err != nil || st.Revision != 1 || len(st.Messages) != 0 {
			close(gen.releaseCh)
			t.Fatalf("excess request %d mutated state: %+v err=%v", i, st, err)
		}
	}

	close(gen.releaseCh)
	inFlightWG.Wait()

	if max := gen.maxSeen.Load(); max != slots {
		t.Fatalf("max concurrent AI calls = %d; want %d", max, slots)
	}
	for i, code := range inFlightCodes {
		if code != http.StatusOK {
			t.Fatalf("in-flight request %d returned %d; want 200", i, code)
		}
		_, st, err := repo.GetPlanning(context.Background(), "owner", tripIDs[i])
		if err != nil || st.Revision != 3 || len(st.Messages) != 2 {
			t.Fatalf("in-flight trip %d state corrupted: %+v err=%v", i, st, err)
		}
	}

	if code := doDiscuss(tripIDs[totalRequests]); code != http.StatusOK {
		t.Fatalf("post-release request returned %d; want 200", code)
	}
}

func TestFailSoftAuthSourceIPRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	users := &loginUsers{}
	handler := New(Dependencies{
		Users:  users,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	sendLogin := func(remoteAddr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(
			http.MethodPost,
			"/sessions",
			strings.NewReader(`{"email":"member@example.com","password":"secret"}`),
		)
		req.RemoteAddr = remoteAddr
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}

	var passed, limited int
	for i := 0; i < 20; i++ {
		w := sendLogin("198.51.100.42:40000")
		switch {
		case i < 10:
			if w.Code != http.StatusCreated {
				t.Fatalf("request %d returned %d %s; want 201", i, w.Code, w.Body.String())
			}
			passed++
		default:
			if w.Code != http.StatusTooManyRequests {
				t.Fatalf("request %d returned %d %s; want 429", i, w.Code, w.Body.String())
			}
			if w.Header().Get("Retry-After") == "" {
				t.Fatalf("request %d missing Retry-After header", i)
			}
			limited++
		}
	}
	if passed != 10 || limited != 10 || users.calls.Load() != 10 {
		t.Fatalf("passed=%d limited=%d loginCalls=%d", passed, limited, users.calls.Load())
	}

	other := sendLogin("198.51.100.99:40000")
	if other.Code != http.StatusCreated {
		t.Fatalf("distinct source IP returned %d; want 201", other.Code)
	}
}

func TestFailSoftPayloadSizeGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	draft := loadBenchPlanDraft(t)
	repo := newMemorySharedPlanRepo("trip", draft)
	svc := sharedplan.New(repo)
	handler := New(Dependencies{
		Users:       &testUsers{},
		Trips:       testTrips{},
		SharedPlans: svc,
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	// Build a >1 MB (1.2 MB) JSON payload for PUT /trips/trip/shared-plan.
	oversized := generated.SaveSharedPlanRequest{
		Revision:             1,
		Plan:                 contractDraft(draft),
		ConfirmedAssumptions: []string{"budget"},
	}
	oversized.Plan.Title = strings.Repeat("A", 1258291)
	oversizedBody, err := json.Marshal(oversized)
	if err != nil {
		t.Fatal(err)
	}
	if len(oversizedBody) <= 1<<20 {
		t.Fatalf("oversized body length = %d; want > 1 MiB", len(oversizedBody))
	}

	req := httptest.NewRequest(http.MethodPut, "/trips/trip/shared-plan", bytes.NewReader(oversizedBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer valid")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized payload status = %d %s; want 413", w.Code, w.Body.String())
	}
	if st, err := repo.GetSharedPlan(context.Background(), "owner", "trip"); err != nil || st.Revision != 1 {
		t.Fatalf("state changed after rejected payload: %+v err=%v", st, err)
	}

	// Normal subsequent request must succeed cleanly.
	normalDraft := draft
	normalDraft.Title = "正常大小更新"
	normalBody, err := json.Marshal(generated.SaveSharedPlanRequest{
		Revision:             1,
		Plan:                 contractDraft(normalDraft),
		ConfirmedAssumptions: []string{"budget"},
	})
	if err != nil {
		t.Fatal(err)
	}
	normalReq := httptest.NewRequest(http.MethodPut, "/trips/trip/shared-plan", bytes.NewReader(normalBody))
	normalReq.Header.Set("Content-Type", "application/json")
	normalReq.Header.Set("Authorization", "Bearer valid")
	normalW := httptest.NewRecorder()
	handler.ServeHTTP(normalW, normalReq)

	if normalW.Code != http.StatusOK {
		t.Fatalf("normal subsequent request status = %d %s; want 200", normalW.Code, normalW.Body.String())
	}
	if st, err := repo.GetSharedPlan(context.Background(), "owner", "trip"); err != nil || st.Revision != 2 || st.Plan.Title != "正常大小更新" {
		t.Fatalf("subsequent save did not persist cleanly: %+v err=%v", st, err)
	}
}

func percentileDuration(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1)*p + 0.5)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func TestFailSoftSharedPlanConcurrentRevisionWrites(t *testing.T) {
	gin.SetMode(gin.TestMode)
	baseDraft := loadBenchPlanDraft(t)
	concurrencies := []int{10, 20, 50}
	const rounds = 20

	for _, n := range concurrencies {
		t.Run(fmt.Sprintf("Concurrency_%d", n), func(t *testing.T) {
			repo := newMemorySharedPlanRepo("trip", baseDraft)
			svc := sharedplan.New(repo)
			handler := New(Dependencies{
				Users:       &testUsers{},
				Trips:       testTrips{},
				SharedPlans: svc,
				Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
			})

			latencies := make([]time.Duration, 0, rounds*n)
			totalOK := 0
			totalConflict := 0

			for round := 0; round < rounds; round++ {
				beforeState, err := repo.GetSharedPlan(context.Background(), "owner", "trip")
				if err != nil {
					t.Fatal(err)
				}
				baseRev := beforeState.Revision

				bodies := make([][]byte, n)
				titles := make([]string, n)
				for i := 0; i < n; i++ {
					d := clonePlanDraft(baseDraft)
					titles[i] = fmt.Sprintf("并发方案-N%d-R%d-W%02d", n, round, i)
					d.Title = titles[i]
					raw, err := json.Marshal(generated.SaveSharedPlanRequest{
						Revision:             baseRev,
						Plan:                 contractDraft(d),
						ConfirmedAssumptions: []string{"budget"},
					})
					if err != nil {
						t.Fatal(err)
					}
					bodies[i] = raw
				}

				type outcome struct {
					code    int
					title   string
					latency time.Duration
				}
				outcomes := make([]outcome, n)
				startGate := make(chan struct{})
				var wg sync.WaitGroup

				for i := 0; i < n; i++ {
					wg.Add(1)
					go func(idx int) {
						defer wg.Done()
						req := httptest.NewRequest(http.MethodPut, "/trips/trip/shared-plan", bytes.NewReader(bodies[idx]))
						req.Header.Set("Content-Type", "application/json")
						req.Header.Set("Authorization", "Bearer valid")
						w := httptest.NewRecorder()

						<-startGate
						t0 := time.Now()
						handler.ServeHTTP(w, req)
						elapsed := time.Since(t0)

						outcomes[idx] = outcome{
							code:    w.Code,
							title:   titles[idx],
							latency: elapsed,
						}
					}(i)
				}
				close(startGate)
				wg.Wait()

				var roundOK, roundConflict int
				var winningTitle string
				for _, out := range outcomes {
					latencies = append(latencies, out.latency)
					switch out.code {
					case http.StatusOK:
						roundOK++
						winningTitle = out.title
					case http.StatusConflict:
						roundConflict++
					default:
						t.Fatalf("N=%d round=%d unexpected status %d", n, round, out.code)
					}
				}
				if roundOK != 1 || roundConflict != n-1 {
					t.Fatalf("N=%d round=%d ok=%d conflict=%d; want ok=1 conflict=%d", n, round, roundOK, roundConflict, n-1)
				}
				afterState, err := repo.GetSharedPlan(context.Background(), "owner", "trip")
				if err != nil {
					t.Fatal(err)
				}
				if afterState.Revision != baseRev+1 {
					t.Fatalf("revision = %d; want %d", afterState.Revision, baseRev+1)
				}
				if afterState.Plan.Title != winningTitle {
					t.Fatalf("silent overwrite detected: stored title=%q; want %q", afterState.Plan.Title, winningTitle)
				}
				totalOK += roundOK
				totalConflict += roundConflict
			}

			slices.Sort(latencies)
			p50 := percentileDuration(latencies, 0.50)
			p95 := percentileDuration(latencies, 0.95)
			p99 := percentileDuration(latencies, 0.99)
			t.Logf(
				"SHARED_PLAN_CONCURRENCY N=%d rounds=%d total=%d ok=%d conflict=%d p50_ms=%.3f p95_ms=%.3f p99_ms=%.3f",
				n, rounds, rounds*n, totalOK, totalConflict,
				float64(p50.Microseconds())/1000.0,
				float64(p95.Microseconds())/1000.0,
				float64(p99.Microseconds())/1000.0,
			)
		})
	}
}

func BenchmarkSharedPlanConcurrentWrites(b *testing.B) {
	gin.SetMode(gin.TestMode)
	baseDraft := loadBenchPlanDraft(b)

	for _, n := range []int{10, 20, 50} {
		b.Run(fmt.Sprintf("N=%d", n), func(b *testing.B) {
			repo := newMemorySharedPlanRepo("trip", baseDraft)
			svc := sharedplan.New(repo)
			handler := New(Dependencies{
				Users:       &testUsers{},
				Trips:       testTrips{},
				SharedPlans: svc,
				Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
			})

			b.ReportAllocs()
			b.ResetTimer()
			for iter := 0; iter < b.N; iter++ {
				b.StopTimer()
				st, err := repo.GetSharedPlan(context.Background(), "owner", "trip")
				if err != nil {
					b.Fatal(err)
				}
				bodies := make([][]byte, n)
				for i := 0; i < n; i++ {
					d := clonePlanDraft(baseDraft)
					d.Title = fmt.Sprintf("bench-N%d-I%d-W%02d", n, iter, i)
					raw, err := json.Marshal(generated.SaveSharedPlanRequest{
						Revision:             st.Revision,
						Plan:                 contractDraft(d),
						ConfirmedAssumptions: []string{"budget"},
					})
					if err != nil {
						b.Fatal(err)
					}
					bodies[i] = raw
				}
				startGate := make(chan struct{})
				var wg sync.WaitGroup
				var okCount, conflictCount atomic.Int32
				b.StartTimer()

				for i := 0; i < n; i++ {
					wg.Add(1)
					go func(body []byte) {
						defer wg.Done()
						req := httptest.NewRequest(http.MethodPut, "/trips/trip/shared-plan", bytes.NewReader(body))
						req.Header.Set("Content-Type", "application/json")
						req.Header.Set("Authorization", "Bearer valid")
						w := httptest.NewRecorder()
						<-startGate
						handler.ServeHTTP(w, req)
						switch w.Code {
						case http.StatusOK:
							okCount.Add(1)
						case http.StatusConflict:
							conflictCount.Add(1)
						}
					}(bodies[i])
				}
				close(startGate)
				wg.Wait()

				if okCount.Load() != 1 || conflictCount.Load() != int32(n-1) {
					b.Fatalf("unexpected outcomes: ok=%d conflict=%d", okCount.Load(), conflictCount.Load())
				}
			}
		})
	}
}

func BenchmarkPayloadGuardReject1200KB(b *testing.B) {
	gin.SetMode(gin.TestMode)
	draft := loadBenchPlanDraft(b)
	repo := newMemorySharedPlanRepo("trip", draft)
	svc := sharedplan.New(repo)
	handler := New(Dependencies{
		Users:       &testUsers{},
		Trips:       testTrips{},
		SharedPlans: svc,
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	oversized := generated.SaveSharedPlanRequest{
		Revision:             1,
		Plan:                 contractDraft(draft),
		ConfirmedAssumptions: []string{"budget"},
	}
	oversized.Plan.Title = strings.Repeat("A", 1258291)
	body, err := json.Marshal(oversized)
	if err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPut, "/trips/trip/shared-plan", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer valid")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusRequestEntityTooLarge {
			b.Fatalf("unexpected status %d", w.Code)
		}
	}
}

func BenchmarkAuthRateLimitReject(b *testing.B) {
	gin.SetMode(gin.TestMode)
	handler := New(Dependencies{
		Users:  &loginUsers{},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	payload := []byte(`{"email":"member@example.com","password":"secret"}`)
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest(http.MethodPost, "/sessions", bytes.NewReader(payload))
		req.RemoteAddr = "198.51.100.77:40000"
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusCreated {
			b.Fatalf("warmup status %d", w.Code)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/sessions", bytes.NewReader(payload))
		req.RemoteAddr = "198.51.100.77:40000"
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusTooManyRequests {
			b.Fatalf("unexpected status %d", w.Code)
		}
	}
}

func BenchmarkAISemaphoreReject(b *testing.B) {
	gin.SetMode(gin.TestMode)
	const slots = 8
	tripIDs := make([]string, slots+1)
	for i := range tripIDs {
		tripIDs[i] = fmt.Sprintf("trip-%02d", i)
	}
	repo := newMemoryPlanningRepo(tripIDs)
	gen := &gatedGenerator{
		draft:       loadBenchPlanDraft(b),
		enteredGoal: slots,
		readyCh:     make(chan struct{}),
		releaseCh:   make(chan struct{}),
	}
	svc := planning.New(repo, gen, 30*time.Second)
	handler := New(Dependencies{
		Users:    &testUsers{},
		Trips:    testTrips{},
		Planning: svc,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	var wg sync.WaitGroup
	for i := 0; i < slots; i++ {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			req := httptest.NewRequest(
				http.MethodPost,
				"/trips/"+id+"/messages",
				strings.NewReader(`{"revision":1,"message":"hold slot"}`),
			)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer valid")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
		}(tripIDs[i])
	}
	<-gen.readyCh

	payload := []byte(`{"revision":1,"message":"excess request"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/trips/"+tripIDs[slots]+"/messages", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer valid")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusTooManyRequests {
			b.Fatalf("unexpected status %d", w.Code)
		}
	}
	b.StopTimer()
	close(gen.releaseCh)
	wg.Wait()
}
