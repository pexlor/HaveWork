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
	mihoyoBaseURL  = "https://jobs.mihoyo.com"
	mihoyoPageURL  = mihoyoBaseURL + "/"
	mihoyoListURL  = "https://ats.openout.mihoyo.com/ats-portal/v1/job/list"
	mihoyoPageSize = 100
)

// MihoyoAdapter reads miHoYo's public self-hosted ATS job list API.
type MihoyoAdapter struct {
	http *HTTPClient
}

func NewMihoyoAdapter() *MihoyoAdapter {
	return &MihoyoAdapter{http: NewHTTPClient()}
}

func (a *MihoyoAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "mihoyo",
		Name:      "米哈游",
		ShortName: "米哈游",
		Color:     "#00a6ed",
		Website:   mihoyoPageURL,
	}
}

type mihoyoAddress struct {
	AddressDetail string `json:"addressDetail"`
}

type mihoyoJob struct {
	ID                string          `json:"id"`
	Title             string          `json:"title"`
	AddressDetailList []mihoyoAddress `json:"addressDetailList"`
	CompetencyType    string          `json:"competencyType"`
	JobNature         string          `json:"jobNature"`
}

type mihoyoResponse struct {
	Code    flexInt `json:"code"`
	Message string  `json:"message"`
	Data    struct {
		List     []mihoyoJob `json:"list"`
		PageNo   int         `json:"pageNo"`
		PageSize int         `json:"pageSize"`
		Total    flexInt     `json:"total"`
	} `json:"data"`
}

func (a *MihoyoAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.fetchPage(ctx, 1)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := int(first.Data.Total)
	if total > 0 && len(first.Data.List) == 0 {
		return model.AdapterResult{}, fmt.Errorf("mihoyo page 1 returned no jobs for total %d", total)
	}

	pages := pageTotal(total, mihoyoPageSize)
	pageJobs := make([][]mihoyoJob, pages)
	pageJobs[0] = first.Data.List

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for page := 2; page <= pages; page++ {
		page := page
		group.Go(func() error {
			response, fetchErr := a.fetchPage(groupCtx, page)
			if fetchErr != nil {
				return fetchErr
			}
			pageJobs[page-1] = response.Data.List
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	jobs := make([]mihoyoJob, 0, total)
	seen := make(map[string]bool)
	for _, pageList := range pageJobs {
		for _, job := range pageList {
			if id := strings.TrimSpace(job.ID); id != "" {
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			jobs = append(jobs, job)
			categoryCounts[mihoyoJobCategory(job)]++
			for _, place := range mihoyoPlaces(job) {
				locationCounts[place]++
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
		rawCategory := mihoyoJobCategory(job)
		jobURL := ""
		if id := strings.TrimSpace(job.ID); id != "" {
			jobURL = mihoyoPageURL + "#/position/" + id
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.Title),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    joinFirst(mihoyoPlaces(job), 2, " / "),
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

func mihoyoJobCategory(job mihoyoJob) string {
	category := strings.TrimSpace(job.CompetencyType)
	if category == "" {
		category = "其他"
	}
	return category
}

func mihoyoPlaces(job mihoyoJob) []string {
	places := make([]string, 0, len(job.AddressDetailList))
	for _, address := range job.AddressDetailList {
		places = append(places, address.AddressDetail)
	}
	return uniqueStrings(places)
}

func (a *MihoyoAdapter) fetchPage(ctx context.Context, page int) (mihoyoResponse, error) {
	payload := map[string]any{
		"pageNo":           page,
		"pageSize":         mihoyoPageSize,
		"channelDetailIds": []int{1},
		"hireType":         0,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return mihoyoResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", mihoyoListURL, body, "application/json", map[string]string{
		"Accept-Language": "zh-CN",
		"current-request": "request",
		"Origin":          mihoyoBaseURL,
		"Referer":         mihoyoPageURL,
	})
	if err != nil {
		return mihoyoResponse{}, fmt.Errorf("mihoyo page %d: %w", page, err)
	}
	var response mihoyoResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return mihoyoResponse{}, fmt.Errorf("mihoyo page %d decode: %w", page, err)
	}
	if response.Code != 0 {
		return mihoyoResponse{}, fmt.Errorf("mihoyo page %d code %d: %s", page, int(response.Code), response.Message)
	}
	return response, nil
}
