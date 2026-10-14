// Package plan defines the publishable outing and its executable invariants.
package plan

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // Keep named timezones available in the minimal runtime image.
)

type Source struct {
	URL         string    `json:"url"`
	Title       string    `json:"title"`
	Excerpt     string    `json:"excerpt"`
	RetrievedAt time.Time `json:"retrieved_at"`
}
type Assumption struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}
type Fact struct {
	Claim      string   `json:"claim"`
	SourceURLs []string `json:"source_urls"`
	Pending    bool     `json:"pending"`
	Note       string   `json:"note"`
}
type Activity struct {
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	Location    string    `json:"location"`
	Description string    `json:"description"`
	Transport   string    `json:"transport"`
}
type Cost struct {
	Label       string `json:"label"`
	AmountMinor int64  `json:"amount_minor"`
}
type Budget struct {
	Currency   string `json:"currency"`
	TotalMinor int64  `json:"total_minor"`
	Items      []Cost `json:"items"`
}
type Stay struct {
	Place    string `json:"place"`
	CheckIn  string `json:"check_in"`
	CheckOut string `json:"check_out"`
}
type Constraints struct {
	EarliestDate         string   `json:"earliest_date"`
	LatestDate           string   `json:"latest_date"`
	MaxBudgetMinor       *int64   `json:"max_budget_minor"`
	RequiredDestinations []string `json:"required_destinations"`
}
type Draft struct {
	Title         string       `json:"title"`
	Timezone      string       `json:"timezone"`
	StartDate     string       `json:"start_date"`
	EndDate       string       `json:"end_date"`
	Participants  int          `json:"participants"`
	Destinations  []string     `json:"destinations"`
	Requirements  []string     `json:"requirements"`
	Constraints   Constraints  `json:"constraints"`
	Unresolved    []string     `json:"unresolved"`
	Activities    []Activity   `json:"activities"`
	Budget        Budget       `json:"budget"`
	LodgingNeeded *bool        `json:"lodging_needed"`
	Lodging       []Stay       `json:"lodging"`
	Assumptions   []Assumption `json:"assumptions"`
	Facts         []Fact       `json:"facts"`
	Sources       []Source     `json:"sources"`
}

// Problems reports missing information and contradictions. Drafts may be incomplete;
// publication requires an empty result and confirmation of every assumption.
func (d Draft) Problems() []string {
	problems := []string{}
	add := func(text string) { problems = append(problems, text) }
	if strings.TrimSpace(d.Title) == "" {
		add("title is required")
	}
	loc, err := time.LoadLocation(d.Timezone)
	if err != nil || d.Timezone == "" {
		add("valid timezone is required")
		loc = time.UTC
	}
	start, e1 := time.ParseInLocation(time.DateOnly, d.StartDate, loc)
	end, e2 := time.ParseInLocation(time.DateOnly, d.EndDate, loc)
	datesOK := e1 == nil && e2 == nil && !end.Before(start) && !end.After(start.AddDate(0, 0, 31))
	if !datesOK {
		add("date range must be valid and at most 32 days")
	}
	if d.Participants < 1 || d.Participants > 1000 {
		add("participants must be between 1 and 1000")
	}
	if len(d.Destinations) == 0 || empty(d.Destinations) {
		add("destinations are required")
	}
	if len(d.Requirements) == 0 || empty(d.Requirements) {
		add("confirmed requirements are required")
	}
	for _, issue := range d.Unresolved {
		add("unresolved: " + issue)
	}
	var earliest, latest time.Time
	if d.Constraints.EarliestDate != "" {
		var err error
		earliest, err = time.ParseInLocation(time.DateOnly, d.Constraints.EarliestDate, loc)
		if err != nil || (datesOK && start.Before(earliest)) {
			add("start violates earliest available date")
		}
	}
	if d.Constraints.LatestDate != "" {
		var err error
		latest, err = time.ParseInLocation(time.DateOnly, d.Constraints.LatestDate, loc)
		if err != nil || (datesOK && end.After(latest)) {
			add("end violates latest available date")
		}
	}
	if !earliest.IsZero() && !latest.IsZero() && latest.Before(earliest) {
		add("availability dates conflict")
	}
	if cap := d.Constraints.MaxBudgetMinor; cap != nil && (*cap < 0 || d.Budget.TotalMinor > *cap) {
		add("budget violates confirmed maximum")
	}
	for _, required := range d.Constraints.RequiredDestinations {
		found := false
		for _, destination := range d.Destinations {
			if strings.EqualFold(strings.TrimSpace(destination), strings.TrimSpace(required)) {
				found = true
			}
		}
		if strings.TrimSpace(required) == "" || !found {
			add("required destination is missing")
		}
	}
	activities := append([]Activity(nil), d.Activities...)
	sort.Slice(activities, func(i, j int) bool { return activities[i].Start.Before(activities[j].Start) })
	days := map[string]bool{}
	if len(activities) == 0 {
		add("activities are required")
	}
	for i, a := range activities {
		if a.Start.IsZero() || !a.End.After(a.Start) || a.End.Sub(a.Start) > 24*time.Hour || strings.TrimSpace(a.Location) == "" || strings.TrimSpace(a.Description) == "" || strings.TrimSpace(a.Transport) == "" {
			add("activities require bounded times, location, description and transport")
		}
		if datesOK && (a.Start.Before(start) || a.End.After(end.AddDate(0, 0, 1))) {
			add("activity falls outside date range")
		}
		if i > 0 && a.Start.Before(activities[i-1].End) {
			add("activities overlap")
		}
		days[a.Start.In(loc).Format(time.DateOnly)] = true
	}
	if datesOK {
		for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
			if !days[day.Format(time.DateOnly)] {
				add("each outing day needs an activity")
			}
		}
	}
	if len(d.Budget.Currency) != 3 || strings.ToUpper(d.Budget.Currency) != d.Budget.Currency || strings.Trim(d.Budget.Currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		add("budget currency must be a three-letter code")
	}
	const maximumBudget int64 = 100000000000
	total := int64(0)
	if len(d.Budget.Items) == 0 {
		add("itemized budget is required")
	}
	for _, c := range d.Budget.Items {
		if strings.TrimSpace(c.Label) == "" || c.AmountMinor < 0 || c.AmountMinor > maximumBudget {
			add("budget item is invalid")
		} else {
			total += c.AmountMinor
		}
	}
	if total != d.Budget.TotalMinor || total < 0 || total > maximumBudget {
		add("budget total must equal item sum")
	}
	if d.LodgingNeeded == nil {
		add("lodging decision is required")
	} else if *d.LodgingNeeded {
		if len(d.Lodging) == 0 {
			add("lodging is required")
		}
		nights := map[string]bool{}
		for _, stay := range d.Lodging {
			in, ei := time.ParseInLocation(time.DateOnly, stay.CheckIn, loc)
			out, eo := time.ParseInLocation(time.DateOnly, stay.CheckOut, loc)
			if strings.TrimSpace(stay.Place) == "" || ei != nil || eo != nil || !out.After(in) || !datesOK || in.Before(start) || out.After(end) {
				add("lodging dates or place are invalid")
				continue
			}
			for day := in; day.Before(out); day = day.AddDate(0, 0, 1) {
				key := day.Format(time.DateOnly)
				if nights[key] {
					add("lodging nights overlap")
				}
				nights[key] = true
			}
		}
		if datesOK {
			for day := start; day.Before(end); day = day.AddDate(0, 0, 1) {
				if !nights[day.Format(time.DateOnly)] {
					add("overnight lodging is missing")
				}
			}
		}
	} else if len(d.Lodging) > 0 {
		add("lodging contradicts lodging decision")
	}
	ids := map[string]bool{}
	for _, a := range d.Assumptions {
		if a.ID == "" || strings.TrimSpace(a.Text) == "" || ids[a.ID] {
			add("assumptions need unique IDs and text")
		}
		ids[a.ID] = true
	}
	sourceURLs := map[string]bool{}
	for _, s := range d.Sources {
		u, e := url.Parse(s.URL)
		if e != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || s.RetrievedAt.IsZero() {
			add("invalid source provenance")
		}
		sourceURLs[s.URL] = true
	}
	for _, f := range d.Facts {
		if strings.TrimSpace(f.Claim) == "" {
			add("fact claim is required")
		}
		if f.Pending {
			if strings.TrimSpace(f.Note) == "" {
				add("pending facts need an explanation")
			}
		} else if len(f.SourceURLs) == 0 {
			add("sourced facts require references")
		}
		for _, ref := range f.SourceURLs {
			if !sourceURLs[ref] {
				add(fmt.Sprintf("unknown source: %s", ref))
			}
		}
	}
	return problems
}
func empty(values []string) bool {
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			return true
		}
	}
	return false
}
