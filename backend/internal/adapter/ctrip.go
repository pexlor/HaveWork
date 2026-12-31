package adapter

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"recruitpulse/internal/domain"
	"recruitpulse/internal/model"
)

const (
	ctripBaseURL  = "https://job.ctrip.com"
	ctripPageURL  = ctripBaseURL + "/"
	ctripListURL  = ctripBaseURL + "/api/hrrecruit/getJobAd"
	ctripPageSize = 100
)

// CtripAdapter reads Ctrip's public experienced-hire job search API.
type CtripAdapter struct {
	http *HTTPClient
}

func NewCtripAdapter() *CtripAdapter {
	return &CtripAdapter{http: NewHTTPClient()}
}

func (a *CtripAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "ctrip",
		Name:      "携程",
		ShortName: "携程",
		Color:     "#2577e3",
		Website:   ctripPageURL,
	}
}

type ctripJob struct {
	ID                 string `json:"id"`
	JobID              string `json:"jobId"`
	JobTitle           string `json:"jobTitle"`
	PublishDate        string `json:"publishDate"`
	CityName           string `json:"cityName"`
	JobFamilyGroupName string `json:"jobFamilyGroupName"`
	BUName             string `json:"buName"`
}

type ctripResponse struct {
	RetCode    string `json:"retCode"`
	RetMessage string `json:"retMessage"`
	RetValue   struct {
		Total int        `json:"total"`
		Jobs  []ctripJob `json:"recruitJobAdList"`
	} `json:"retValue"`
}

func (a *CtripAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.fetchPage(ctx, 1)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := first.RetValue.Total
	if total > 0 && len(first.RetValue.Jobs) == 0 {
		return model.AdapterResult{}, fmt.Errorf("ctrip page 1 returned no jobs for total %d", total)
	}

	pages := pageTotal(total, ctripPageSize)
	pageJobs := make([][]ctripJob, pages)
	pageJobs[0] = first.RetValue.Jobs

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for page := 2; page <= pages; page++ {
		page := page
		group.Go(func() error {
			response, fetchErr := a.fetchPage(groupCtx, page)
			if fetchErr != nil {
				return fetchErr
			}
			pageJobs[page-1] = response.RetValue.Jobs
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	jobs := make([]ctripJob, 0, total)
	seen := make(map[string]bool)
	for _, pageList := range pageJobs {
		for _, job := range pageList {
			key := strings.TrimSpace(job.JobID)
			if key == "" {
				key = strings.TrimSpace(job.ID)
			}
			if key != "" {
				if seen[key] {
					continue
				}
				seen[key] = true
			}
			jobs = append(jobs, job)
			categoryCounts[ctripJobCategory(job)]++
			if city := strings.TrimSpace(job.CityName); city != "" {
				locationCounts[city]++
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
		rawCategory := ctripJobCategory(job)
		jobID := strings.TrimSpace(job.JobID)
		if jobID == "" {
			jobID = strings.TrimSpace(job.ID)
		}
		jobURL := ""
		if jobID != "" {
			jobURL = ctripPageURL + "#/experienced/job-detail/" + jobID
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.JobTitle),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    strings.TrimSpace(job.CityName),
			PublishedAt: dateFromText(job.PublishDate, now.Location()),
			URL:         jobURL,
		})
	}

	return model.AdapterResult{
		TotalJobs:        total,
		RawCategories:    sortedMapCounts(categoryCounts),
		RecruitmentTypes: socialRecruitmentTypes(total),
		Locations:        domain.SortedTopLocations(sortedMapCounts(locationCounts), 8),
		SampleJobs:       sampleJobs,
	}, nil
}

func ctripJobCategory(job ctripJob) string {
	category := strings.TrimSpace(job.JobFamilyGroupName)
	if category == "" {
		category = strings.TrimSpace(job.BUName)
	}
	if category == "" {
		category = "其他"
	}
	return category
}

func (a *CtripAdapter) fetchPage(ctx context.Context, page int) (ctripResponse, error) {
	payload := map[string]any{
		"condition": map[string]any{
			"fromId":             []string{},
			"keyword":            "",
			"kind":               []string{},
			"country":            []string{},
			"city":               []string{},
			"bucode":             []string{},
			"jobFamilyCode":      []string{},
			"jobFamilyGroupCode": []string{},
			"category":           1,
		},
		"pager": map[string]string{
			"index": strconv.Itoa(page),
			"size":  strconv.Itoa(ctripPageSize),
		},
		"head": map[string]string{
			"language": "zh_CN",
			"version":  "1",
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return ctripResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", ctripListURL, body, "application/json", map[string]string{
		"Origin":  ctripBaseURL,
		"Referer": ctripPageURL,
	})
	if err != nil {
		return ctripResponse{}, fmt.Errorf("ctrip page %d: %w", page, err)
	}
	var response ctripResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return ctripResponse{}, fmt.Errorf("ctrip page %d decode: %w", page, err)
	}
	if response.RetCode != "201" {
		return ctripResponse{}, fmt.Errorf("ctrip page %d code %s: %s", page, response.RetCode, response.RetMessage)
	}
	return response, nil
}
