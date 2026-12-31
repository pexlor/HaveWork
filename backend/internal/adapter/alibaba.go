package adapter

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"recruitpulse/internal/domain"
	"recruitpulse/internal/model"
)

const (
	alibabaBaseURL      = "https://talent.alibaba.com"
	alibabaPositionPage = alibabaBaseURL + "/off-campus/position-list"
	alibabaCategories   = alibabaBaseURL + "/category/unified/list"
	alibabaSearch       = alibabaBaseURL + "/position/search"
)

var csrfPattern = regexp.MustCompile(`__token__\s*:\s*"([^"]+)"`)

// AlibabaAdapter reads Alibaba Group's official social recruitment portal.
type AlibabaAdapter struct {
	http *HTTPClient
}

func NewAlibabaAdapter() *AlibabaAdapter {
	return &AlibabaAdapter{http: NewHTTPClientWithJar()}
}

func (a *AlibabaAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "alibaba",
		Name:      "阿里巴巴",
		ShortName: "阿里",
		Color:     "#ff6a00",
		Website:   alibabaPositionPage,
	}
}

type alibabaCategory struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

type alibabaCategoryResponse struct {
	Success  bool              `json:"success"`
	ErrorMsg *string           `json:"errorMsg"`
	Content  []alibabaCategory `json:"content"`
}

type alibabaJob struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	Categories    []string `json:"categories"`
	WorkLocations []string `json:"workLocations"`
	PublishTime   int64    `json:"publishTime"`
	PositionURL   string   `json:"positionUrl"`
}

type alibabaSearchResponse struct {
	Success  bool    `json:"success"`
	ErrorMsg *string `json:"errorMsg"`
	Content  struct {
		Datas      []alibabaJob `json:"datas"`
		TotalCount int          `json:"totalCount"`
	} `json:"content"`
}

func (a *AlibabaAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	token, err := a.bootstrap(ctx)
	if err != nil {
		return model.AdapterResult{}, err
	}

	categoriesBody, err := a.http.Do(ctx, "POST", alibabaCategories+"?_csrf="+url.QueryEscape(token), []byte(`{"language":"zh"}`), "application/json", a.headers())
	if err != nil {
		return model.AdapterResult{}, fmt.Errorf("alibaba categories: %w", err)
	}
	var categoriesResponse alibabaCategoryResponse
	if err := json.Unmarshal(categoriesBody, &categoriesResponse); err != nil {
		return model.AdapterResult{}, fmt.Errorf("alibaba categories decode: %w", err)
	}
	if !categoriesResponse.Success {
		return model.AdapterResult{}, fmt.Errorf("alibaba categories failed: %s", errorMessage(categoriesResponse.ErrorMsg))
	}

	first, err := a.search(ctx, token, 10, "")
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := first.Content.TotalCount

	counts := make([]model.CategoryCount, len(categoriesResponse.Content))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(3)
	for i, category := range categoriesResponse.Content {
		i, category := i, category
		group.Go(func() error {
			response, fetchErr := a.search(groupCtx, token, 1, category.Code)
			if fetchErr != nil {
				return fmt.Errorf("alibaba category %s: %w", category.Name, fetchErr)
			}
			counts[i] = model.CategoryCount{Name: category.Name, Count: response.Content.TotalCount}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	sum := 0
	rawCategories := make([]model.CategoryCount, 0, len(counts)+1)
	for _, item := range counts {
		if item.Count > 0 {
			rawCategories = append(rawCategories, item)
			sum += item.Count
		}
	}
	if total > sum {
		rawCategories = append(rawCategories, model.CategoryCount{Name: "其他", Count: total - sum})
	}
	rawCategories = sortedMapCountsFromSlice(rawCategories)

	limit := 8
	if len(first.Content.Datas) < limit {
		limit = len(first.Content.Datas)
	}
	sampleJobs := make([]model.SampleJob, 0, limit)
	for _, job := range first.Content.Datas[:limit] {
		rawCategory := "其他"
		if len(job.Categories) > 0 && strings.TrimSpace(job.Categories[0]) != "" {
			rawCategory = strings.TrimSpace(job.Categories[0])
		}
		locations := job.WorkLocations
		if len(locations) > 2 {
			locations = locations[:2]
		}
		published := ""
		if job.PublishTime > 0 {
			published = time.UnixMilli(job.PublishTime).In(now.Location()).Format("2006-01-02")
		}
		jobURL := strings.TrimSpace(job.PositionURL)
		if strings.HasPrefix(jobURL, "/") {
			jobURL = alibabaBaseURL + jobURL
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.Name),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    strings.Join(locations, " / "),
			PublishedAt: published,
			URL:         jobURL,
		})
	}

	return model.AdapterResult{
		TotalJobs:        total,
		RawCategories:    rawCategories,
		RecruitmentTypes: socialRecruitmentTypes(total),
		SampleJobs:       sampleJobs,
	}, nil
}

func (a *AlibabaAdapter) bootstrap(ctx context.Context) (string, error) {
	body, err := a.http.Do(ctx, "GET", alibabaPositionPage, nil, "", a.headers())
	if err != nil {
		return "", fmt.Errorf("alibaba bootstrap: %w", err)
	}
	match := csrfPattern.FindSubmatch(body)
	if len(match) < 2 || len(match[1]) == 0 {
		return "", fmt.Errorf("alibaba bootstrap: csrf token not found")
	}
	return string(match[1]), nil
}

func (a *AlibabaAdapter) search(ctx context.Context, token string, pageSize int, categories string) (alibabaSearchResponse, error) {
	payload := map[string]any{
		"channel":     "group_official_site",
		"language":    "zh",
		"pageIndex":   1,
		"pageSize":    pageSize,
		"key":         "",
		"categories":  categories,
		"circleCodes": []string{},
		"regions":     "",
		"deptCodes":   []string{},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return alibabaSearchResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", alibabaSearch+"?_csrf="+url.QueryEscape(token), body, "application/json", a.headers())
	if err != nil {
		return alibabaSearchResponse{}, fmt.Errorf("alibaba position search: %w", err)
	}
	var response alibabaSearchResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return alibabaSearchResponse{}, fmt.Errorf("alibaba position search decode: %w", err)
	}
	if !response.Success {
		return alibabaSearchResponse{}, fmt.Errorf("alibaba position search failed: %s", errorMessage(response.ErrorMsg))
	}
	return response, nil
}

func (a *AlibabaAdapter) headers() map[string]string {
	return map[string]string{
		"Referer": alibabaPositionPage,
		"Origin":  alibabaBaseURL,
	}
}

func errorMessage(value *string) string {
	if value == nil || *value == "" {
		return "unknown error"
	}
	return *value
}
