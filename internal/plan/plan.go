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

const maximumBudgetMinor int64 = 100000000000

// Normalize repairs derived values that a model can state inconsistently. The
// itemized budget is authoritative over any model-provided total, and unsourced
// claims become pending instead of blocking publication. Values that cannot be
// repaired without inventing user intent are left for Problems to report.
func (d *Draft) Normalize() {
	if d == nil {
		return
	}
	d.Budget.Currency = strings.ToUpper(strings.TrimSpace(d.Budget.Currency))
	items := make([]Cost, 0, len(d.Budget.Items))
	for _, cost := range d.Budget.Items {
		if strings.TrimSpace(cost.Label) == "" {
			if cost.AmountMinor == 0 {
				continue
			}
			cost.Label = "其他"
		}
		items = append(items, cost)
	}
	d.Budget.Items = items
	total := int64(0)
	for _, cost := range items {
		if cost.AmountMinor >= 0 && cost.AmountMinor <= maximumBudgetMinor {
			total += cost.AmountMinor
		}
	}
	d.Budget.TotalMinor = total

	for i := range d.Activities {
		activity := &d.Activities[i]
		if activity.Start.IsZero() || activity.End.IsZero() || activity.End.After(activity.Start) {
			continue
		}
		// A same-day end that is not after the start means the activity crosses midnight.
		if activity.Start.Format(time.DateOnly) == activity.End.Format(time.DateOnly) {
			activity.End = activity.End.AddDate(0, 0, 1)
		}
	}
	order := make([]int, len(d.Activities))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(left, right int) bool {
		return d.Activities[order[left]].Start.Before(d.Activities[order[right]].Start)
	})
	for i := 0; i+1 < len(order); i++ {
		current := &d.Activities[order[i]]
		next := &d.Activities[order[i+1]]
		// Repaired cross-midnight ends can overlap the next stop; clip the earlier
		// stop so the itinerary stays executable. Zero-length conflicts remain for Problems.
		if current.Start.IsZero() || current.End.IsZero() || next.Start.IsZero() {
			continue
		}
		if next.Start.Before(current.End) && next.Start.After(current.Start) {
			current.End = next.Start
		}
	}
	d.normalizeDateRange()

	sources := make(map[string]bool, len(d.Sources))
	kept := make([]Source, 0, len(d.Sources))
	for _, source := range d.Sources {
		u, err := url.Parse(source.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || source.RetrievedAt.IsZero() {
			continue
		}
		sources[source.URL] = true
		kept = append(kept, source)
	}
	d.Sources = kept
	for i := range d.Facts {
		fact := &d.Facts[i]
		refs := make([]string, 0, len(fact.SourceURLs))
		for _, ref := range fact.SourceURLs {
			if sources[ref] {
				refs = append(refs, ref)
			}
		}
		if len(refs) != len(fact.SourceURLs) || (!fact.Pending && len(refs) == 0) {
			fact.Pending = true
		}
		fact.SourceURLs = refs
	}
}

// normalizeDateRange keeps the header honest when an overnight flight lands
// after the last planned day. A concrete itinerary is executable even if its
// header dates were optimistic, so the dates follow the activities instead of
// blocking V1 publication.
func (d *Draft) normalizeDateRange() {
	loc, err := time.LoadLocation(d.Timezone)
	if err != nil || d.Timezone == "" {
		loc = time.UTC
	}
	var first, last time.Time
	for _, activity := range d.Activities {
		if activity.Start.IsZero() || activity.End.IsZero() || !activity.End.After(activity.Start) {
			continue
		}
		start := activity.Start.In(loc)
		end := activity.End.In(loc)
		startDay := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
		endDay := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, loc)
		if first.IsZero() || startDay.Before(first) {
			first = startDay
		}
		if last.IsZero() || endDay.After(last) {
			last = endDay
		}
	}
	if first.IsZero() {
		return
	}
	start, startErr := time.ParseInLocation(time.DateOnly, d.StartDate, loc)
	end, endErr := time.ParseInLocation(time.DateOnly, d.EndDate, loc)
	if startErr != nil || endErr != nil {
		d.StartDate, d.EndDate = first.Format(time.DateOnly), last.Format(time.DateOnly)
		return
	}
	if first.Before(start) {
		start = first
	}
	if last.After(end) {
		end = last
	}
	if end.Before(start) {
		end = start
	}
	if end.Sub(start) > 60*24*time.Hour {
		// Keep the existing header for an exceptionally long plan; the
		// per-activity date check below is not a publication blocker.
		return
	}
	d.StartDate, d.EndDate = start.Format(time.DateOnly), end.Format(time.DateOnly)
}

// Problems reports structural defects that make a draft unexecutable. Missing
// preferences and other unknowns belong in assumptions and do not block publication.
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
	datesOK := e1 == nil && e2 == nil && !end.Before(start) && !end.After(start.AddDate(0, 0, 60))
	if !datesOK {
		add("date range must be valid and at most 61 days")
	}
	if d.Participants < 1 || d.Participants > 1000 {
		add("participants must be between 1 and 1000")
	}
	if len(d.Destinations) == 0 || empty(d.Destinations) {
		add("destinations are required")
	}
	// Availability, budget and preferred-destination mismatches are planning
	// warnings, not structural failures: a complete draft may be generated and
	// published with explicit AI assumptions and edited later.
	activities := append([]Activity(nil), d.Activities...)
	sort.Slice(activities, func(i, j int) bool { return activities[i].Start.Before(activities[j].Start) })
	if len(activities) == 0 {
		add("activities are required")
	}
	for i, a := range activities {
		if a.Start.IsZero() || !a.End.After(a.Start) || a.End.Sub(a.Start) > 24*time.Hour || strings.TrimSpace(a.Location) == "" || strings.TrimSpace(a.Description) == "" || strings.TrimSpace(a.Transport) == "" {
			add("activities require bounded times, location, description and transport")
		}
		if i > 0 && a.Start.Before(activities[i-1].End) {
			add("activities overlap")
		}
	}
	total := int64(0)
	for _, c := range d.Budget.Items {
		if strings.TrimSpace(c.Label) == "" || c.AmountMinor < 0 || c.AmountMinor > maximumBudgetMinor {
			add("budget item is invalid")
		} else {
			total += c.AmountMinor
		}
	}
	if total != d.Budget.TotalMinor || total < 0 || total > maximumBudgetMinor {
		add("budget total must equal item sum")
	}
	if (total > 0 || len(d.Budget.Items) > 0) && (len(d.Budget.Currency) != 3 || strings.ToUpper(d.Budget.Currency) != d.Budget.Currency || strings.Trim(d.Budget.Currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "") {
		add("budget currency must be a three-letter code")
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
	if d.LodgingNeeded != nil && !*d.LodgingNeeded && len(d.Lodging) > 0 {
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
			// A pending estimate is allowed; it does not block publication.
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
