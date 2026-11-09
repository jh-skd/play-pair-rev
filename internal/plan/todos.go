package plan

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Jason-skd/play-pair-rev/internal/fault"
)

type TodoKind string

const (
	InformationTodo  TodoKind = "information"
	ConfirmationTodo TodoKind = "confirmation"
	ConflictTodo     TodoKind = "conflict"
)

type TodoSubject string

const (
	GeneralSubject      TodoSubject = "general"
	DatesSubject        TodoSubject = "dates"
	ParticipantsSubject TodoSubject = "participants"
	DestinationSubject  TodoSubject = "destination"
	MeetingPointSubject TodoSubject = "meeting_point"
	ActivitiesSubject   TodoSubject = "activities"
	BudgetSubject       TodoSubject = "budget"
	TransportSubject    TodoSubject = "transport"
	MealSubject         TodoSubject = "meal"
	LodgingSubject      TodoSubject = "lodging"
	SourcesSubject      TodoSubject = "sources"
)

type TodoStatus string

const (
	TodoPending   TodoStatus = "pending"
	TodoResolved  TodoStatus = "resolved"
	TodoCancelled TodoStatus = "cancelled"
)

type Todo struct {
	ID            string      `json:"id"`
	Kind          TodoKind    `json:"kind"`
	Subject       TodoSubject `json:"subject"`
	Title         string      `json:"title"`
	Description   string      `json:"description"`
	Status        TodoStatus  `json:"status"`
	BlocksPublish bool        `json:"blocks_publish"`
}

// UnmarshalJSON requires explicit fields so an omitted blocks_publish cannot
// silently turn a model-produced task into an optional decision.
func (t *Todo) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for _, key := range []string{"id", "kind", "subject", "title", "description", "status", "blocks_publish"} {
		value, exists := fields[key]
		if !exists || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fault.Invalid
		}
	}
	type wireTodo Todo
	var value wireTodo
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	*t = Todo(value)
	return nil
}

func (d Draft) ValidateTodos() error {
	if len(d.Todos) > 200 {
		return fault.Invalid
	}
	ids := make(map[string]bool, len(d.Todos))
	for _, todo := range d.Todos {
		if strings.TrimSpace(todo.ID) == "" || ids[todo.ID] || strings.TrimSpace(todo.Title) == "" || utf8.RuneCountInString(todo.Title) > 200 {
			return fault.Invalid
		}
		ids[todo.ID] = true
		switch todo.Kind {
		case InformationTodo, ConfirmationTodo, ConflictTodo:
		default:
			return fault.Invalid
		}
		switch todo.Subject {
		case GeneralSubject, DatesSubject, ParticipantsSubject, DestinationSubject, MeetingPointSubject, ActivitiesSubject, BudgetSubject, TransportSubject, MealSubject, LodgingSubject, SourcesSubject:
		default:
			return fault.Invalid
		}
		switch todo.Status {
		case TodoPending, TodoResolved, TodoCancelled:
		default:
			return fault.Invalid
		}
	}
	return nil
}

// ValidateConfirmations accepts only explicit approvals of active confirmation tasks.
// A model-produced resolved status is never evidence of user approval.
func (d Draft) ValidateConfirmations(confirmed []string) error {
	if len(confirmed) > 200 {
		return fault.Invalid
	}
	available := make(map[string]bool, len(d.Todos))
	for _, todo := range d.Todos {
		if todo.Kind == ConfirmationTodo && todo.Status != TodoCancelled {
			available[todo.ID] = true
		}
	}
	seen := make(map[string]bool, len(confirmed))
	for _, id := range confirmed {
		if !available[id] || seen[id] {
			return fault.Invalid
		}
		seen[id] = true
	}
	return nil
}

// WithTodoStatuses derives confirmation status without modifying the stored draft.
func (d Draft) WithTodoStatuses(confirmed []string) Draft {
	d.Todos = append([]Todo{}, d.Todos...)
	for i := range d.Todos {
		todo := &d.Todos[i]
		if todo.Kind == ConfirmationTodo && todo.Status != TodoCancelled {
			todo.Status = TodoPending
			if slices.Contains(confirmed, todo.ID) {
				todo.Status = TodoResolved
			}
		}
	}
	return d
}

func (d Draft) HasBlockingTodos(confirmed []string) bool {
	for _, todo := range d.WithTodoStatuses(confirmed).Todos {
		if todo.Status == TodoPending && todo.BlocksPublish {
			return true
		}
	}
	return false
}

// RetainTodos prevents an omitted task from silently disappearing during generation.
// Resolving or cancelling a task requires an explicit updated entry alongside the plan.
func (d *Draft) RetainTodos(previous *Draft) {
	if previous == nil {
		return
	}
	seen := make(map[string]bool, len(d.Todos))
	for _, todo := range d.Todos {
		seen[todo.ID] = true
	}
	for _, todo := range previous.Todos {
		if !seen[todo.ID] {
			d.Todos = append(d.Todos, todo)
		}
	}
}

// RetainedConfirmations preserves user approvals only for unchanged decisions.
// Model output cannot introduce approvals or reuse one for an edited suggestion.
func (d Draft) RetainedConfirmations(previous Draft, confirmed []string) []string {
	approved := []string{}
	for _, todo := range d.Todos {
		for _, old := range previous.Todos {
			if todo.ID == old.ID && todo.Kind == ConfirmationTodo && old.Kind == ConfirmationTodo &&
				todo.Subject == old.Subject && todo.Title == old.Title &&
				todo.Description == old.Description && todo.BlocksPublish == old.BlocksPublish &&
				todo.Status != TodoCancelled && old.Status != TodoCancelled && slices.Contains(confirmed, todo.ID) {
				approved = append(approved, todo.ID)
			}
		}
	}
	return approved
}
