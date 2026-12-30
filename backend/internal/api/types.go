package api

import "recruitpulse/internal/model"

type ScheduleView struct {
	Hour      int    `json:"hour"`
	Minute    int    `json:"minute"`
	Timezone  string `json:"timezone"`
	NextRunAt string `json:"nextRunAt"`
}

type FilterSelection struct {
	Company  string `json:"company"`
	Category string `json:"category"`
	GroupBy  string `json:"groupBy"`
	Days     int    `json:"days"`
}

type CompanyOption struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ShortName string `json:"shortName"`
	Color     string `json:"color"`
	Website   string `json:"website"`
	TotalJobs int    `json:"totalJobs"`
	Status    string `json:"status"`
}

type FilterOptions struct {
	Companies  []CompanyOption       `json:"companies"`
	Categories []model.CategoryCount `json:"categories"`
}

type CompanyStat struct {
	ID               string                `json:"id"`
	Name             string                `json:"name"`
	ShortName        string                `json:"shortName"`
	Color            string                `json:"color"`
	Website          string                `json:"website"`
	TotalJobs        int                   `json:"totalJobs"`
	Share            float64               `json:"share"`
	Delta            *int                  `json:"delta"`
	Status           string                `json:"status"`
	LastSyncedAt     string                `json:"lastSyncedAt"`
	TopCategory      string                `json:"topCategory"`
	Categories       []model.CategoryCount `json:"categories"`
	RecruitmentTypes map[string]int        `json:"recruitmentTypes,omitempty"`
}

type CompanyContribution struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	ShortName string  `json:"shortName"`
	Color     string  `json:"color"`
	Count     int     `json:"count"`
	Share     float64 `json:"share"`
}

type CategoryStat struct {
	Name      string                `json:"name"`
	Count     int                   `json:"count"`
	Share     float64               `json:"share"`
	Delta     *int                  `json:"delta"`
	Companies []CompanyContribution `json:"companies"`
}

type Summary struct {
	TotalJobs         int                  `json:"totalJobs"`
	PreviousTotalJobs *int                 `json:"previousTotalJobs"`
	Delta             *int                 `json:"delta"`
	CompanyCount      int                  `json:"companyCount"`
	CategoryCount     int                  `json:"categoryCount"`
	TopCategory       *model.CategoryCount `json:"topCategory"`
	LastSyncedAt      string               `json:"lastSyncedAt"`
	LastRunStatus     string               `json:"lastRunStatus"`
}

type TrendSeries struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Color  string `json:"color"`
	Values []*int `json:"values"`
}

type Trend struct {
	Dates   []string      `json:"dates"`
	Series  []TrendSeries `json:"series"`
	GroupBy string        `json:"groupBy"`
}

type RecentJob struct {
	CompanyID    string `json:"companyId"`
	CompanyName  string `json:"companyName"`
	CompanyColor string `json:"companyColor"`
	Title        string `json:"title"`
	Category     string `json:"category"`
	RawCategory  string `json:"rawCategory,omitempty"`
	Location     string `json:"location,omitempty"`
	PublishedAt  string `json:"publishedAt,omitempty"`
	URL          string `json:"url,omitempty"`
}

type DashboardResponse struct {
	GeneratedAt   string          `json:"generatedAt"`
	RangeDays     int             `json:"rangeDays"`
	Filters       FilterSelection `json:"filters"`
	FilterOptions FilterOptions   `json:"filterOptions"`
	Summary       Summary         `json:"summary"`
	CompanyStats  []CompanyStat   `json:"companyStats"`
	CategoryStats []CategoryStat  `json:"categoryStats"`
	Trend         Trend           `json:"trend"`
	RecentJobs    []RecentJob     `json:"recentJobs"`
	RecentRuns    []model.SyncRun `json:"recentRuns"`
	Schedule      ScheduleView    `json:"schedule"`
	ActiveSync    *model.SyncRun  `json:"activeSync"`
}

type SyncStatusResponse struct {
	ActiveSync *model.SyncRun `json:"activeSync"`
	LatestRun  *model.SyncRun `json:"latestRun"`
	Schedule   ScheduleView   `json:"schedule"`
}

type SyncTriggerResponse struct {
	Accepted bool          `json:"accepted"`
	Run      model.SyncRun `json:"run"`
	Message  string        `json:"message,omitempty"`
}
