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
	huaweiBaseURL  = "https://career.huawei.com"
	huaweiPageURL  = huaweiBaseURL + "/cn/social-recruitment-job-list"
	huaweiListURL  = "https://apigw-dgg-b0.huawei.com/api/apig/channelhw/recruitmentPosition/pub/getJobPage?X-HW-ID=app_000000035886"
	huaweiPageSize = 100
)

// HuaweiAdapter reads Huawei's public social recruitment API.
type HuaweiAdapter struct {
	http *HTTPClient
}

func NewHuaweiAdapter() *HuaweiAdapter {
	return &HuaweiAdapter{http: NewHTTPClient()}
}

func (a *HuaweiAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "huawei",
		Name:      "华为",
		ShortName: "华为",
		Color:     "#c7000b",
		Website:   huaweiPageURL,
	}
}

type huaweiJob struct {
	JobName        string `json:"jobName"`
	JobFamilyName  string `json:"jobFamilyName"`
	WorkPlace      string `json:"workPlace"`
	LastUpdateDate string `json:"lastUpdateDate"`
	DeptName       string `json:"deptName"`
}

type huaweiResponse struct {
	Status string `json:"status"`
	Data   struct {
		PageVO struct {
			TotalRows  flexInt `json:"totalRows"`
			TotalPages flexInt `json:"totalPages"`
		} `json:"pageVO"`
		Result []huaweiJob `json:"result"`
	} `json:"data"`
}

func (a *HuaweiAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.fetchPage(ctx, 1)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := int(first.Data.PageVO.TotalRows)
	if total > 0 && len(first.Data.Result) == 0 {
		return model.AdapterResult{}, fmt.Errorf("huawei page 1 returned no jobs for total %d", total)
	}

	pages := int(first.Data.PageVO.TotalPages)
	if pages <= 0 {
		pages = pageTotal(total, huaweiPageSize)
	}
	if pages > maxAdapterPages {
		pages = maxAdapterPages
	}
	if pages < 1 {
		pages = 1
	}
	pageJobs := make([][]huaweiJob, pages)
	pageJobs[0] = first.Data.Result

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for page := 2; page <= pages; page++ {
		page := page
		group.Go(func() error {
			response, fetchErr := a.fetchPage(groupCtx, page)
			if fetchErr != nil {
				return fetchErr
			}
			pageJobs[page-1] = response.Data.Result
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	jobs := make([]huaweiJob, 0, total)
	for _, pageList := range pageJobs {
		for _, job := range pageList {
			jobs = append(jobs, job)
			categoryCounts[huaweiJobCategory(job)]++
			for _, place := range huaweiPlaces(job) {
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
		rawCategory := huaweiJobCategory(job)
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.JobName),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    joinFirst(huaweiPlaces(job), 2, " / "),
			PublishedAt: dateFromText(job.LastUpdateDate, now.Location()),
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

func huaweiJobCategory(job huaweiJob) string {
	category := strings.TrimSpace(job.JobFamilyName)
	if category == "" {
		category = "其他"
	}
	return category
}

func huaweiPlaces(job huaweiJob) []string {
	return uniqueStrings(splitLocationText(job.WorkPlace))
}

func (a *HuaweiAdapter) fetchPage(ctx context.Context, page int) (huaweiResponse, error) {
	payload := map[string]any{
		"curPage":  page,
		"pageSize": huaweiPageSize,
		"jobType":  "SR",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return huaweiResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", huaweiListURL, body, "application/json", map[string]string{
		"X-HW-ID":             "app_000000035886",
		"x-jalor-tenantAlias": "hcm",
		"x-alb-gray":          "prod",
		"x-language":          "zh_CN",
		"x-Referer":           "https://career.huawei.com/cn",
		"Origin":              huaweiBaseURL,
		"Referer":             huaweiPageURL,
	})
	if err != nil {
		return huaweiResponse{}, fmt.Errorf("huawei page %d: %w", page, err)
	}
	var response huaweiResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return huaweiResponse{}, fmt.Errorf("huawei page %d decode: %w", page, err)
	}
	if response.Status != "SUCCESS" {
		return huaweiResponse{}, fmt.Errorf("huawei page %d status %s", page, response.Status)
	}
	return response, nil
}
