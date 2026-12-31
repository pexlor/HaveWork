package adapter

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"recruitpulse/internal/domain"
	"recruitpulse/internal/model"
)

const byteDanceSearchURL = "https://jobs.bytedance.com/api/v1/search/job/posts"

var byteDanceTopCategories = []struct {
	ID   string
	Name string
}{
	{"6704215862603155720", "研发"},
	{"6704215864629004552", "产品"},
	{"6704215882479962371", "运营"},
	{"6709824272514156812", "设计"},
	{"6704215901438216462", "市场"},
	{"6709824272505768200", "销售"},
	{"6704215913488451847", "职能 / 支持"},
}

// ByteDanceAdapter reads ByteDance's public Jobs portal API.
type ByteDanceAdapter struct {
	http *HTTPClient
}

func NewByteDanceAdapter() *ByteDanceAdapter {
	return &ByteDanceAdapter{http: NewHTTPClient()}
}

func (a *ByteDanceAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "bytedance",
		Name:      "字节跳动",
		ShortName: "字节",
		Color:     "#111827",
		Website:   "https://jobs.bytedance.com/",
	}
}

type byteDanceCategory struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Parent *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"parent"`
}

type byteDanceJob struct {
	ID          string             `json:"id"`
	Title       string             `json:"title"`
	PublishTime int64              `json:"publish_time"`
	JobCategory *byteDanceCategory `json:"job_category"`
	CityInfo    *struct {
		Name string `json:"name"`
	} `json:"city_info"`
}

type byteDanceResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Count       int            `json:"count"`
		JobPostList []byteDanceJob `json:"job_post_list"`
	} `json:"data"`
}

func (a *ByteDanceAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.search(ctx, 100, 0, []string{})
	if err != nil {
		return model.AdapterResult{}, err
	}

	known := make(map[string]bool)
	categories := make([]struct{ ID, Name string }, 0, len(byteDanceTopCategories)+1)
	for _, category := range byteDanceTopCategories {
		known[category.ID] = true
		categories = append(categories, struct{ ID, Name string }{category.ID, category.Name})
	}
	for _, job := range first.Data.JobPostList {
		if job.JobCategory == nil {
			continue
		}
		id, name := job.JobCategory.ID, job.JobCategory.Name
		if job.JobCategory.Parent != nil && job.JobCategory.Parent.ID != "" {
			id, name = job.JobCategory.Parent.ID, job.JobCategory.Parent.Name
		}
		if id != "" && !known[id] {
			known[id] = true
			categories = append(categories, struct{ ID, Name string }{id, name})
		}
	}

	counts := make([]model.CategoryCount, len(categories))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(3)
	for i, category := range categories {
		i, category := i, category
		group.Go(func() error {
			response, fetchErr := a.search(groupCtx, 1, 0, []string{category.ID})
			if fetchErr != nil {
				return fmt.Errorf("bytedance category %s: %w", category.Name, fetchErr)
			}
			counts[i] = model.CategoryCount{Name: category.Name, Count: response.Data.Count}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	rawCategories := make([]model.CategoryCount, 0, len(counts))
	sum := 0
	for _, item := range counts {
		if item.Count > 0 {
			rawCategories = append(rawCategories, item)
			sum += item.Count
		}
	}
	rawCategories = sortedMapCountsFromSlice(rawCategories)
	total := sum
	if total == 0 {
		total = first.Data.Count
	}

	limit := 8
	if len(first.Data.JobPostList) < limit {
		limit = len(first.Data.JobPostList)
	}
	sampleJobs := make([]model.SampleJob, 0, limit)
	for _, job := range first.Data.JobPostList[:limit] {
		rawCategory := "其他"
		if job.JobCategory != nil && strings.TrimSpace(job.JobCategory.Name) != "" {
			rawCategory = strings.TrimSpace(job.JobCategory.Name)
		}
		location := ""
		if job.CityInfo != nil {
			location = strings.TrimSpace(job.CityInfo.Name)
		}
		published := ""
		if job.PublishTime > 0 {
			published = time.UnixMilli(job.PublishTime).In(now.Location()).Format("2006-01-02")
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.Title),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    location,
			PublishedAt: published,
			URL:         "https://jobs.bytedance.com/experienced/position/" + url.PathEscape(job.ID) + "/detail",
		})
	}

	return model.AdapterResult{
		TotalJobs:        total,
		RawCategories:    rawCategories,
		RecruitmentTypes: socialRecruitmentTypes(total),
		SampleJobs:       sampleJobs,
	}, nil
}

func (a *ByteDanceAdapter) search(ctx context.Context, limit, offset int, categoryIDs []string) (byteDanceResponse, error) {
	if categoryIDs == nil {
		categoryIDs = []string{}
	}
	query := url.Values{}
	query.Set("keyword", "")
	query.Set("limit", strconv.Itoa(limit))
	query.Set("offset", strconv.Itoa(offset))
	query.Set("job_category_id_list", strings.Join(categoryIDs, ","))
	query.Set("tag_id_list", "")
	query.Set("location_code_list", "")
	query.Set("subject_id_list", "")
	query.Set("recruitment_type_id_list", "")
	query.Set("job_function_id_list", "")
	query.Set("portal_type", "6")
	query.Set("job_post_type", "")

	payload := map[string]any{
		"keyword":                  "",
		"limit":                    limit,
		"offset":                   offset,
		"job_category_id_list":     categoryIDs,
		"tag_id_list":              []string{},
		"location_code_list":       []string{},
		"subject_id_list":          []string{},
		"recruitment_type_id_list": []string{},
		"job_function_id_list":     []string{},
		"portal_type":              6,
		"job_post_type":            0,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return byteDanceResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", byteDanceSearchURL+"?"+query.Encode(), body, "application/json", map[string]string{
		"Referer": "https://jobs.bytedance.com/",
		"Origin":  "https://jobs.bytedance.com",
	})
	if err != nil {
		return byteDanceResponse{}, fmt.Errorf("bytedance job search: %w", err)
	}
	var response byteDanceResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return byteDanceResponse{}, fmt.Errorf("bytedance job search decode: %w", err)
	}
	if response.Code != 0 {
		return byteDanceResponse{}, fmt.Errorf("bytedance job search code %d: %s", response.Code, response.Message)
	}
	return response, nil
}
