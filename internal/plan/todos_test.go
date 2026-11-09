package plan

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

func TestTodoReadiness(t *testing.T) {
	for _, tc := range []struct {
		name        string
		kind        TodoKind
		status      TodoStatus
		blocking    bool
		confirmed   []string
		wantBlocked bool
	}{
		{"missing information", InformationTodo, TodoPending, true, nil, true},
		{"resolved information", InformationTodo, TodoResolved, true, nil, false},
		{"conflict", ConflictTodo, TodoPending, true, nil, true},
		{"cancelled", ConflictTodo, TodoCancelled, true, nil, false},
		{"optional", InformationTodo, TodoPending, false, nil, false},
		{"unapproved confirmation", ConfirmationTodo, TodoPending, true, nil, true},
		{"forged resolved confirmation", ConfirmationTodo, TodoResolved, true, nil, true},
		{"approved confirmation", ConfirmationTodo, TodoPending, true, []string{"decision"}, false},
		{"optional confirmation", ConfirmationTodo, TodoPending, false, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := Draft{Todos: []Todo{{ID: "decision", Kind: tc.kind, Subject: BudgetSubject, Title: "确认预算", Status: tc.status, BlocksPublish: tc.blocking}}}
			if err := draft.ValidateTodos(); err != nil {
				t.Fatal(err)
			}
			if got := draft.HasBlockingTodos(tc.confirmed); got != tc.wantBlocked {
				t.Fatalf("blocked=%v want=%v", got, tc.wantBlocked)
			}
			if draft.Todos[0].Status != tc.status {
				t.Fatal("readiness mutated source")
			}
		})
	}
}

func TestTodoValidation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Draft)
	}{
		{"duplicate id", func(d *Draft) { d.Todos = append(d.Todos, d.Todos[0]) }},
		{"empty id", func(d *Draft) { d.Todos[0].ID = " " }},
		{"empty title", func(d *Draft) { d.Todos[0].Title = " " }},
		{"unknown kind", func(d *Draft) { d.Todos[0].Kind = "task" }},
		{"unknown subject", func(d *Draft) { d.Todos[0].Subject = "anything" }},
		{"unknown status", func(d *Draft) { d.Todos[0].Status = "done" }},
		{"too many", func(d *Draft) { d.Todos = make([]Todo, 201) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := example(t)
			tc.change(&d)
			if !errors.Is(d.ValidateTodos(), fault.Invalid) {
				t.Fatal("invalid TODO accepted")
			}
		})
	}
}

func TestTodoConfirmationTargets(t *testing.T) {
	d := example(t)
	d.Todos = append(d.Todos, Todo{ID: "departure", Kind: InformationTodo, Subject: TransportSubject, Title: "补充出发站", Status: TodoPending, BlocksPublish: true}, Todo{ID: "cancelled", Kind: ConfirmationTodo, Subject: MealSubject, Title: "确认午餐", Status: TodoCancelled})
	for _, ids := range [][]string{{"unknown"}, {"budget", "budget"}, {"departure"}, {"cancelled"}} {
		if !errors.Is(d.ValidateConfirmations(ids), fault.Invalid) {
			t.Fatalf("accepted %v", ids)
		}
	}
	if err := d.ValidateConfirmations([]string{"budget"}); err != nil {
		t.Fatal(err)
	}
	if !d.HasBlockingTodos([]string{"budget"}) {
		t.Fatal("confirmation bypassed missing departure information")
	}
}

func TestTodoUpdatesRetainOmittedTasks(t *testing.T) {
	previous := example(t)
	next := Draft{Todos: []Todo{{ID: "budget", Kind: ConfirmationTodo, Subject: BudgetSubject, Title: "预算不再适用", Status: TodoCancelled}}}
	previous.Todos = append(previous.Todos, Todo{ID: "departure", Kind: InformationTodo, Subject: TransportSubject, Title: "补充出发站", Status: TodoPending, BlocksPublish: true})
	next.RetainTodos(&previous)
	next.RetainTodos(&previous)
	if len(next.Todos) != 2 || next.Todos[0].Status != TodoCancelled || !reflect.DeepEqual(next.Todos[1], previous.Todos[1]) {
		t.Fatalf("lost or duplicated tasks: %+v", next.Todos)
	}
}

func TestEditedSuggestionsRequireNewConfirmation(t *testing.T) {
	previous := example(t)
	for _, tc := range []struct {
		name   string
		change func(*Todo)
		want   []string
	}{
		{"unchanged", func(t *Todo) {}, []string{"budget"}},
		{"new id", func(t *Todo) { t.ID = "invented" }, []string{}},
		{"changed description", func(t *Todo) { t.Description = "预算变为800元" }, []string{}},
		{"changed subject", func(t *Todo) { t.Subject = MealSubject }, []string{}},
		{"cancelled", func(t *Todo) { t.Status = TodoCancelled }, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := example(t)
			tc.change(&next.Todos[0])
			if got := next.RetainedConfirmations(previous, []string{"budget"}); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("approvals=%v want=%v", got, tc.want)
			}
		})
	}
	if got := previous.RetainedConfirmations(previous, nil); len(got) != 0 {
		t.Fatalf("invented approval: %v", got)
	}
}
