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
	xiaomiBaseURL  = "https://hr.xiaomi.com"
	xiaomiPageURL  = xiaomiBaseURL + "/website/opportunities.html"
	xiaomiListURL  = xiaomiBaseURL + "/website/api/agent/searchJobPage"
	xiaomiPageSize = 100
)

type XiaomiAdapter struct {
	http *HTTPClient
}

func NewXiaomiAdapter() *XiaomiAdapter {
	return &XiaomiAdapter{http: NewHTTPClient()}
}

func (a *XiaomiAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "xiaomi",
		Name:      "小米",
		ShortName: "小米",
		Color:     "#ff6900",
		Website:   xiaomiPageURL,
	}
}

type xiaomiJob struct {
	ID               int64    `json:"id"`
	Title            string   `json:"title"`
	CityZhNames      []string `json:"cityZhNames"`
	LevelOneDeptName string   `json:"levelOneDeptName"`
	PublishTime      string   `json:"publishTime"`
	URL              string   `json:"url"`
}

type xiaomiResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		PageTotal int         `json:"pageTotal"`
		Total     int         `json:"total"`
		List      []xiaomiJob `json:"list"`
	} `json:"data"`
}

func (a *XiaomiAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.fetchPage(ctx, 1)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := first.Data.Total
	if total > 0 && len(first.Data.List) == 0 {
		return model.AdapterResult{}, fmt.Errorf("xiaomi page 1 returned no jobs for total %d", total)
	}
	pages := pageTotal(total, xiaomiPageSize)
	if first.Data.PageTotal > 0 && first.Data.PageTotal < pages {
		pages = first.Data.PageTotal
	}
	pageLists := make([][]xiaomiJob, pages)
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
	jobs := make([]xiaomiJob, 0, total)
	for _, pageJobs := range pageLists {
		for _, job := range pageJobs {
			jobs = append(jobs, job)
			category := domain.NormalizeCategory(job.Title)
			categoryCounts[category]++
			for _, location := range uniqueStrings(job.CityZhNames) {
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
		category := domain.NormalizeCategory(job.Title)
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.Title),
			Category:    category,
			RawCategory: category,
			Location:    joinFirst(job.CityZhNames, 2, " / "),
			PublishedAt: dateFromText(job.PublishTime, now.Location()),
			URL:         strings.TrimSpace(job.URL),
		})
	}

	return model.AdapterResult{
		TotalJobs:     total,
		RawCategories: sortedMapCounts(categoryCounts),
		Locations:     domain.SortedTopLocations(sortedMapCounts(locationCounts), 8),
		SampleJobs:    sampleJobs,
	}, nil
}

func (a *XiaomiAdapter) fetchPage(ctx context.Context, page int) (xiaomiResponse, error) {
	target := fmt.Sprintf("%s?keyword=&cityZhNames=&pageSize=%d&pageNum=%d", xiaomiListURL, xiaomiPageSize, page)
	body, err := a.http.Do(ctx, "GET", target, nil, "", nil)
	if err != nil {
		return xiaomiResponse{}, fmt.Errorf("xiaomi page %d: %w", page, err)
	}
	var response xiaomiResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return xiaomiResponse{}, fmt.Errorf("xiaomi page %d decode: %w", page, err)
	}
	if response.Code != 0 {
		return xiaomiResponse{}, fmt.Errorf("xiaomi page %d code %d: %s", page, response.Code, response.Message)
	}
	return response, nil
}
