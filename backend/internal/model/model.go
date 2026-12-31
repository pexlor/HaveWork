package model

import "time"

const (
	RunStatusRunning = "running"
	RunStatusSuccess = "success"
	RunStatusPartial = "partial"
	RunStatusFailed  = "failed"

	SnapshotStatusOK    = "ok"
	SnapshotStatusError = "error"

	DefaultTimezone = "Asia/Shanghai"
)

// Schedule controls the daily synchronization time.
type Schedule struct {
	Hour     int    `json:"hour"`
	Minute   int    `json:"minute"`
	Timezone string `json:"timezone"`
}

// CategoryCount is a named count used for raw or normalized categories.
type CategoryCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// SampleJob is a lightweight job card displayed on the dashboard.
type SampleJob struct {
	Title       string `json:"title"`
	Category    string `json:"category"`
	RawCategory string `json:"rawCategory,omitempty"`
	Location    string `json:"location,omitempty"`
	PublishedAt string `json:"publishedAt,omitempty"`
	URL         string `json:"url,omitempty"`
}

// CompanySnapshot is one company's snapshot for a single day.
type CompanySnapshot struct {
	CompanyID        string          `json:"companyId"`
	CompanyName      string          `json:"companyName"`
	SnapshotDate     string          `json:"snapshotDate"`
	FetchedAt        string          `json:"fetchedAt"`
	TotalJobs        int             `json:"totalJobs"`
	Categories       []CategoryCount `json:"categories"`
	RawCategories    []CategoryCount `json:"rawCategories"`
	RecruitmentTypes map[string]int  `json:"recruitmentTypes,omitempty"`
	Locations        []CategoryCount `json:"locations,omitempty"`
	SampleJobs       []SampleJob     `json:"sampleJobs"`
	Status           string          `json:"status"`
	ErrorMessage     string          `json:"errorMessage,omitempty"`
	RunID            int64           `json:"runId,omitempty"`
}

// RunDetail records the outcome for one company inside a sync run.
type RunDetail struct {
	CompanyID   string `json:"companyId"`
	CompanyName string `json:"companyName"`
	OK          bool   `json:"ok"`
	TotalJobs   int    `json:"totalJobs"`
	DurationMs  int64  `json:"durationMs"`
	Error       string `json:"error,omitempty"`
}

// SyncRun describes one full synchronization attempt.
type SyncRun struct {
	ID                 int64       `json:"id"`
	Trigger            string      `json:"trigger"`
	Status             string      `json:"status"`
	StartedAt          string      `json:"startedAt"`
	FinishedAt         *string     `json:"finishedAt,omitempty"`
	DurationMs         int64       `json:"durationMs"`
	TotalJobs          int         `json:"totalJobs"`
	CompaniesOK        int         `json:"companiesOk"`
	CompaniesCompleted int         `json:"companiesCompleted"`
	CompaniesTotal     int         `json:"companiesTotal"`
	ErrorMessage       string      `json:"errorMessage,omitempty"`
	Details            []RunDetail `json:"details"`
}

// AdapterResult is the raw output returned by a company source adapter.
type AdapterResult struct {
	TotalJobs        int
	RawCategories    []CategoryCount
	RecruitmentTypes map[string]int
	Locations        []CategoryCount
	SampleJobs       []SampleJob
}

// CompanyDefinition describes one configured official recruitment source.
type CompanyDefinition struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ShortName string `json:"shortName"`
	Color     string `json:"color"`
	Website   string `json:"website"`
}

// NormalizeTime renders a time in the configured timezone as RFC3339.
func NormalizeTime(t time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	return t.In(loc).Format(time.RFC3339)
}

// DateIn returns the YYYY-MM-DD date for t in loc.
func DateIn(t time.Time, loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	return t.In(loc).Format("2006-01-02")
}
