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
	pddBaseURL   = "https://careers.pddglobalhr.com"
	pddPageURL   = pddBaseURL + "/campus/grad"
	pddListURL   = pddBaseURL + "/api/careers/api/recruit/position/list"
	pddInternURL = pddBaseURL + "/api/careers/api/recruit/position/train/list"
	pddPageSize  = 10
)

type PDDAdapter struct {
	http *HTTPClient
}

func NewPDDAdapter() *PDDAdapter {
	return &PDDAdapter{http: NewHTTPClient()}
}

func (a *PDDAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "pdd",
		Name:      "拼多多",
		ShortName: "拼多多",
		Color:     "#e02e24",
		Website:   pddPageURL,
	}
}

type pddJob struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	WorkLocation     string `json:"workLocation"`
	WorkLocationName string `json:"workLocationName"`
	JobName          string `json:"jobName"`
	ReleaseTime      int64  `json:"releaseTime"`
}

type pddListResponse struct {
	Success   bool   `json:"success"`
	ErrorCode int    `json:"errorCode"`
	ErrorMsg  string `json:"errorMsg"`
	Result    *struct {
		Total flexInt  `json:"total"`
		List  []pddJob `json:"list"`
	} `json:"result"`
}

func (a *PDDAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	campusJobs, err := a.fetchEndpoint(ctx, pddListURL)
	if err != nil {
		return model.AdapterResult{}, err
	}
	internJobs, err := a.fetchEndpoint(ctx, pddInternURL)
	if err != nil {
		return model.AdapterResult{}, err
	}

	jobs := make([]pddJob, 0, len(campusJobs)+len(internJobs))
	seen := make(map[string]bool)
	recruitmentTypes := map[string]int{}
	for _, item := range []struct {
		name string
		list []pddJob
	}{
		{name: "校招", list: campusJobs},
		{name: "实习", list: internJobs},
	} {
		for _, job := range item.list {
			if job.ID != "" {
				if seen[job.ID] {
					continue
				}
				seen[job.ID] = true
			}
			jobs = append(jobs, job)
			recruitmentTypes[item.name]++
		}
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	for _, job := range jobs {
		category := strings.TrimSpace(job.JobName)
		if category == "" {
			category = "其他"
		}
		categoryCounts[category]++
		location := strings.TrimSpace(job.WorkLocationName)
		if location == "" {
			location = strings.TrimSpace(job.WorkLocation)
		}
		if location != "" {
			locationCounts[location]++
		}
	}

	limit := 8
	if len(jobs) < limit {
		limit = len(jobs)
	}
	sampleJobs := make([]model.SampleJob, 0, limit)
	for _, job := range jobs[:limit] {
		rawCategory := strings.TrimSpace(job.JobName)
		if rawCategory == "" {
			rawCategory = "其他"
		}
		location := strings.TrimSpace(job.WorkLocationName)
		if location == "" {
			location = strings.TrimSpace(job.WorkLocation)
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.Name),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    location,
			PublishedAt: dateFromMillis(job.ReleaseTime, now.Location()),
		})
	}

	if len(recruitmentTypes) == 0 {
		recruitmentTypes = nil
	}
	return model.AdapterResult{
		TotalJobs:        len(jobs),
		RawCategories:    sortedMapCounts(categoryCounts),
		RecruitmentTypes: recruitmentTypes,
		Locations:        domain.SortedTopLocations(sortedMapCounts(locationCounts), 8),
		SampleJobs:       sampleJobs,
	}, nil
}

func (a *PDDAdapter) fetchEndpoint(ctx context.Context, endpoint string) ([]pddJob, error) {
	first, err := a.fetchPage(ctx, endpoint, 1)
	if err != nil {
		return nil, err
	}
	if first.Result == nil {
		return nil, nil
	}
	total := int(first.Result.Total)
	if total > 0 && len(first.Result.List) == 0 {
		return nil, fmt.Errorf("pdd endpoint %s returned no jobs for total %d", endpoint, total)
	}
	pages := pageTotal(total, pddPageSize)
	jobs := append([]pddJob(nil), first.Result.List...)
	for page := 2; page <= pages; page++ {
		response, fetchErr := a.fetchPage(ctx, endpoint, page)
		if fetchErr != nil {
			return nil, fetchErr
		}
		if response.Result == nil || len(response.Result.List) == 0 {
			break
		}
		jobs = append(jobs, response.Result.List...)
	}
	return jobs, nil
}

func (a *PDDAdapter) fetchPage(ctx context.Context, endpoint string, page int) (pddListResponse, error) {
	payload := map[string]any{
		"page":     page,
		"pageSize": pddPageSize,
		"t":        nil,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return pddListResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", endpoint, body, "application/json", map[string]string{
		"Referer": pddPageURL,
		"Origin":  pddBaseURL,
	})
	if err != nil {
		return pddListResponse{}, fmt.Errorf("pdd page %d: %w", page, err)
	}
	var response pddListResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return pddListResponse{}, fmt.Errorf("pdd page %d decode: %w", page, err)
	}
	if !response.Success {
		return pddListResponse{}, fmt.Errorf("pdd page %d failed (%d): %s", page, response.ErrorCode, response.ErrorMsg)
	}
	return response, nil
}
