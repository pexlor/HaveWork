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
	xiaohongshuBaseURL  = "https://job.xiaohongshu.com"
	xiaohongshuPageURL  = xiaohongshuBaseURL + "/social/position"
	xiaohongshuListURL  = xiaohongshuBaseURL + "/websiterecruit/position/pageQueryPosition"
	xiaohongshuPageSize = 100
)

type XiaohongshuAdapter struct {
	http *HTTPClient
}

func NewXiaohongshuAdapter() *XiaohongshuAdapter {
	return &XiaohongshuAdapter{http: NewHTTPClient()}
}

func (a *XiaohongshuAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "xiaohongshu",
		Name:      "小红书",
		ShortName: "小红书",
		Color:     "#ff2442",
		Website:   xiaohongshuPageURL,
	}
}

type xiaohongshuJob struct {
	PositionID   int64  `json:"positionId"`
	PositionName string `json:"positionName"`
	Workplace    string `json:"workplace"`
	PublishTime  string `json:"publishTime"`
	JobType      string `json:"jobType"`
}

type xiaohongshuResponse struct {
	StatusCode int    `json:"statusCode"`
	Success    bool   `json:"success"`
	ErrorMsg   string `json:"errorMsg"`
	Data       struct {
		Total     int              `json:"total"`
		TotalPage int              `json:"totalPage"`
		List      []xiaohongshuJob `json:"list"`
	} `json:"data"`
}

func (a *XiaohongshuAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.fetchPage(ctx, 1)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := first.Data.Total
	if total > 0 && len(first.Data.List) == 0 {
		return model.AdapterResult{}, fmt.Errorf("xiaohongshu page 1 returned no jobs for total %d", total)
	}
	pages := first.Data.TotalPage
	if pages < 1 {
		pages = pageTotal(total, xiaohongshuPageSize)
	}
	if pages > maxAdapterPages {
		pages = maxAdapterPages
	}
	pageLists := make([][]xiaohongshuJob, pages)
	pageLists[0] = first.Data.List

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for page := 2; page <= pages; page++ {
		page := page
		group.Go(func() error {
			response, fetchErr := a.fetchPage(groupCtx, page)
			if fetchErr != nil {
				return fetchErr
			}
			pageLists[page-1] = response.Data.List
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	jobs := make([]xiaohongshuJob, 0, total)
	for _, pageJobs := range pageLists {
		for _, job := range pageJobs {
			jobs = append(jobs, job)
			category := strings.TrimSpace(job.JobType)
			if category == "" {
				category = "其他"
			}
			categoryCounts[category]++
			for _, location := range uniqueStrings(splitLocationText(job.Workplace)) {
				locationCounts[location]++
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
		rawCategory := strings.TrimSpace(job.JobType)
		if rawCategory == "" {
			rawCategory = "其他"
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.PositionName),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    joinFirst(splitLocationText(job.Workplace), 2, " / "),
			PublishedAt: dateFromText(job.PublishTime, now.Location()),
			URL:         xiaohongshuBaseURL + "/social/position/" + strconv.FormatInt(job.PositionID, 10),
		})
	}

	recruitmentTypes := map[string]int{}
	if total > 0 {
		recruitmentTypes["社招"] = total
	}
	return model.AdapterResult{
		TotalJobs:        total,
		RawCategories:    sortedMapCounts(categoryCounts),
		RecruitmentTypes: recruitmentTypes,
		Locations:        domain.SortedTopLocations(sortedMapCounts(locationCounts), 8),
		SampleJobs:       sampleJobs,
	}, nil
}

func (a *XiaohongshuAdapter) fetchPage(ctx context.Context, page int) (xiaohongshuResponse, error) {
	payload := map[string]any{
		"positionName": "",
		"pageNum":      page,
		"pageSize":     xiaohongshuPageSize,
		"recruitType":  "social",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return xiaohongshuResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", xiaohongshuListURL, body, "application/json", map[string]string{
		"Referer": xiaohongshuPageURL,
		"Origin":  xiaohongshuBaseURL,
	})
	if err != nil {
		return xiaohongshuResponse{}, fmt.Errorf("xiaohongshu page %d: %w", page, err)
	}
	var response xiaohongshuResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return xiaohongshuResponse{}, fmt.Errorf("xiaohongshu page %d decode: %w", page, err)
	}
	if response.StatusCode != 200 {
		return xiaohongshuResponse{}, fmt.Errorf("xiaohongshu page %d status %d: %s", page, response.StatusCode, response.ErrorMsg)
	}
	return response, nil
}
