package adapter

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"recruitpulse/internal/domain"
	"recruitpulse/internal/model"
)

const (
	sheinBaseURL  = "https://careers.shein.com"
	sheinPageURL  = sheinBaseURL + "/All-Jobs"
	sheinListURL  = sheinBaseURL + "/api/v1/open/grw/front/jobPage"
	sheinPageSize = 100
)

// SHEINAdapter reads SHEIN's public career API, limited to China openings.
type SHEINAdapter struct {
	http *HTTPClient
}

func NewSHEINAdapter() *SHEINAdapter {
	return &SHEINAdapter{http: NewHTTPClient()}
}

func (a *SHEINAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "shein",
		Name:      "SHEIN",
		ShortName: "SHEIN",
		Color:     "#1f2937",
		Website:   sheinPageURL,
	}
}

type sheinCity struct {
	CityName string `json:"cityName"`
}

type sheinJob struct {
	JobID           string      `json:"jobId"`
	JobTitle        string      `json:"jobTitle"`
	JobCategoryName string      `json:"jobCategoryName"`
	JobTypeID       string      `json:"jobTypeId"`
	ReleaseDate     string      `json:"releaseDate"`
	JobDetailURL    string      `json:"jobDetailUrl"`
	CityName        *string     `json:"cityName"`
	CityInfos       []sheinCity `json:"cityInfos"`
}

type sheinResponse struct {
	Code string `json:"code"`
	Msg  string `json:"msg"`
	Info struct {
		Current int        `json:"current"`
		Size    int        `json:"size"`
		Total   int        `json:"total"`
		Records []sheinJob `json:"records"`
	} `json:"info"`
}

func (a *SHEINAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.fetchPage(ctx, 1)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := first.Info.Total
	if total > 0 && len(first.Info.Records) == 0 {
		return model.AdapterResult{}, fmt.Errorf("shein page 1 returned no jobs for total %d", total)
	}

	pages := pageTotal(total, sheinPageSize)
	pageJobs := make([][]sheinJob, pages)
	pageJobs[0] = first.Info.Records

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for page := 2; page <= pages; page++ {
		page := page
		group.Go(func() error {
			response, fetchErr := a.fetchPage(groupCtx, page)
			if fetchErr != nil {
				return fetchErr
			}
			pageJobs[page-1] = response.Info.Records
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	recruitmentTypes := make(map[string]int)
	jobs := make([]sheinJob, 0, total)
	seen := make(map[string]bool)
	for _, pageList := range pageJobs {
		for _, job := range pageList {
			if id := strings.TrimSpace(job.JobID); id != "" {
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			jobs = append(jobs, job)
			categoryCounts[sheinJobCategory(job)]++
			for _, city := range sheinCities(job) {
				locationCounts[city]++
			}
			if recruitmentType := sheinRecruitmentType(job.JobTypeID); recruitmentType != "" {
				recruitmentTypes[recruitmentType]++
			}
		}
	}
	if len(jobs) > 0 {
		total = len(jobs)
	}
	limit := 8
	if len(jobs) < limit {
		limit = len(jobs)
	}
	sampleJobs := make([]model.SampleJob, 0, limit)
	for _, job := range jobs[:limit] {
		rawCategory := sheinJobCategory(job)
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.JobTitle),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    joinFirst(sheinCities(job), 2, " / "),
			PublishedAt: dateFromText(job.ReleaseDate, now.Location()),
			URL:         strings.TrimSpace(job.JobDetailURL),
		})
	}

	return model.AdapterResult{
		TotalJobs:        total,
		RawCategories:    sortedMapCounts(categoryCounts),
		RecruitmentTypes: recruitmentTypesOrNil(recruitmentTypes),
		Locations:        domain.SortedTopLocations(sortedMapCounts(locationCounts), 8),
		SampleJobs:       sampleJobs,
	}, nil
}

func sheinJobCategory(job sheinJob) string {
	category := strings.TrimSpace(job.JobCategoryName)
	if category == "" {
		category = "其他"
	}
	return category
}

func sheinCities(job sheinJob) []string {
	cities := make([]string, 0, 1+len(job.CityInfos))
	if job.CityName != nil {
		cities = append(cities, *job.CityName)
	}
	for _, city := range job.CityInfos {
		cities = append(cities, city.CityName)
	}
	return uniqueStrings(cities)
}

func sheinRecruitmentType(value string) string {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "SOCIAL":
		return "社招"
	case "CAMPUS":
		return "校招"
	case "PRACTICE", "INTERN":
		return "实习"
	default:
		return strings.TrimSpace(value)
	}
}

func (a *SHEINAdapter) fetchPage(ctx context.Context, page int) (sheinResponse, error) {
	payload := map[string]any{
		"current":        page,
		"cityName":       "",
		"jobCategoryIds": []string{},
		"countryIds":     []string{"CHN"},
		"cityIds":        []string{},
		"jobTypeIds":     []string{},
		"jobIds":         []string{},
		"key":            "",
		"langCode":       "EN",
		"size":           sheinPageSize,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return sheinResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", sheinListURL, body, "application/json", map[string]string{
		"Origin":  sheinBaseURL,
		"Referer": sheinPageURL,
	})
	if err != nil {
		return sheinResponse{}, fmt.Errorf("shein page %d: %w", page, err)
	}
	var response sheinResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return sheinResponse{}, fmt.Errorf("shein page %d decode: %w", page, err)
	}
	if response.Code != "0" {
		return sheinResponse{}, fmt.Errorf("shein page %d code %s: %s", page, response.Code, response.Msg)
	}
	return response, nil
}
