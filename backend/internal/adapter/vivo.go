package adapter

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"recruitpulse/internal/domain"
	"recruitpulse/internal/model"
)

const (
	vivoPageURL  = "https://hr.vivo.com/jobs"
	vivoBaseURL  = "https://hr.vivo.com"
	vivoListURL  = vivoBaseURL + "/api/social/webSite/portal/page"
	vivoPageSize = 100
)

// VivoAdapter reads vivo's public social recruitment portal API.
type VivoAdapter struct {
	http *HTTPClient
}

func NewVivoAdapter() *VivoAdapter {
	return &VivoAdapter{http: NewHTTPClient()}
}

func (a *VivoAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "vivo",
		Name:      "vivo",
		ShortName: "vivo",
		Color:     "#415fff",
		Website:   vivoPageURL,
	}
}

type vivoLocation struct {
	City     string `json:"city"`
	Location string `json:"location"`
}

type vivoJob struct {
	JobID           string         `json:"job_id"`
	JobTitle        string         `json:"job_title"`
	JobCategory     string         `json:"job_category"`
	JobLocationList []vivoLocation `json:"job_location_list"`
	JobDesc         string         `json:"job_desc"`
	Hot             bool           `json:"hot"`
}

type vivoResponse struct {
	Code flexInt   `json:"code"`
	Data []vivoJob `json:"data"`
}

func (a *VivoAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	jobs := make([]vivoJob, 0)
	seen := make(map[string]bool)
	for page := 1; page <= maxAdapterPages; page++ {
		response, err := a.fetchPage(ctx, page)
		if err != nil {
			return model.AdapterResult{}, err
		}
		if len(response.Data) == 0 {
			break
		}
		for _, job := range response.Data {
			if id := strings.TrimSpace(job.JobID); id != "" {
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			jobs = append(jobs, job)
		}
		if len(response.Data) < vivoPageSize {
			break
		}
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	for _, job := range jobs {
		categoryCounts[vivoJobCategory(job)]++
		for _, city := range vivoCities(job) {
			locationCounts[city]++
		}
	}

	limit := 8
	if len(jobs) < limit {
		limit = len(jobs)
	}
	sampleJobs := make([]model.SampleJob, 0, limit)
	for _, job := range jobs[:limit] {
		rawCategory := vivoJobCategory(job)
		jobURL := ""
		if id := strings.TrimSpace(job.JobID); id != "" {
			jobURL = vivoBaseURL + "/job-detail?job_id=" + id
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.JobTitle),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    joinFirst(vivoCities(job), 2, " / "),
			URL:         jobURL,
		})
	}

	return model.AdapterResult{
		TotalJobs:        len(jobs),
		RawCategories:    sortedMapCounts(categoryCounts),
		RecruitmentTypes: socialRecruitmentTypes(len(jobs)),
		Locations:        domain.SortedTopLocations(sortedMapCounts(locationCounts), 8),
		SampleJobs:       sampleJobs,
	}, nil
}

func vivoJobCategory(job vivoJob) string {
	category := strings.TrimSpace(job.JobCategory)
	if category == "" {
		category = "其他"
	}
	return category
}

func vivoCities(job vivoJob) []string {
	cities := make([]string, 0, len(job.JobLocationList))
	for _, location := range job.JobLocationList {
		cities = append(cities, location.City)
	}
	return uniqueStrings(cities)
}

func (a *VivoAdapter) fetchPage(ctx context.Context, page int) (vivoResponse, error) {
	payload := map[string]any{
		"city_code_list":       []string{},
		"company_id":           1,
		"group_id":             1,
		"user_id":              nil,
		"job_category_id_list": []string{},
		"keyword":              "",
		"max_results":          vivoPageSize,
		"page":                 page,
		"yoe_list":             []string{},
		"loading":              true,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return vivoResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", vivoListURL, body, "application/json", map[string]string{
		"Origin":  vivoBaseURL,
		"Referer": vivoPageURL,
	})
	if err != nil {
		return vivoResponse{}, fmt.Errorf("vivo page %d: %w", page, err)
	}
	var response vivoResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return vivoResponse{}, fmt.Errorf("vivo page %d decode: %w", page, err)
	}
	if response.Code != 0 {
		return vivoResponse{}, fmt.Errorf("vivo page %d code %d", page, int(response.Code))
	}
	return response, nil
}
