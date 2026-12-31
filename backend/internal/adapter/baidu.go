package adapter

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"recruitpulse/internal/domain"
	"recruitpulse/internal/model"
)

const (
	baiduBaseURL = "https://talent.baidu.com"
	baiduPosts   = baiduBaseURL + "/httservice/getPostListNew"
	baiduDict    = baiduBaseURL + "/httservice/getSearchCompDicInfo"
)

// BaiduAdapter reads Baidu Talent's public social recruitment API.
type BaiduAdapter struct {
	http *HTTPClient
}

func NewBaiduAdapter() *BaiduAdapter {
	return &BaiduAdapter{http: NewHTTPClient()}
}

func (a *BaiduAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "baidu",
		Name:      "百度",
		ShortName: "百度",
		Color:     "#2932e1",
		Website:   "https://talent.baidu.com/jobs/social",
	}
}

type flexInt int

func (value *flexInt) UnmarshalJSON(data []byte) error {
	text := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if text == "" || text == "null" {
		*value = 0
		return nil
	}
	var parsed int
	if _, err := fmt.Sscanf(text, "%d", &parsed); err != nil {
		return fmt.Errorf("parse integer %q: %w", text, err)
	}
	*value = flexInt(parsed)
	return nil
}

type baiduDictionaryResponse struct {
	Status string `json:"status"`
	Data   struct {
		PostTypes []struct {
			Code string `json:"code"`
			Name string `json:"name"`
		} `json:"postType"`
	} `json:"data"`
}

type baiduPost struct {
	PostID      string `json:"postId"`
	Name        string `json:"name"`
	PostType    string `json:"postType"`
	WorkPlace   string `json:"workPlace"`
	PublishDate string `json:"publishDate"`
	UpdateDate  string `json:"updateDate"`
}

type baiduListResponse struct {
	Status  string `json:"status"`
	Message string `json:"message"`
	Data    struct {
		Total flexInt     `json:"total"`
		List  []baiduPost `json:"list"`
	} `json:"data"`
}

func (a *BaiduAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	headers := map[string]string{
		"Referer": "https://talent.baidu.com/jobs/social",
		"Origin":  "https://talent.baidu.com",
	}
	dictionaryBody, err := a.http.Do(ctx, "GET", baiduDict, nil, "", headers)
	if err != nil {
		return model.AdapterResult{}, fmt.Errorf("baidu dictionary: %w", err)
	}
	var dictionary baiduDictionaryResponse
	if err := json.Unmarshal(dictionaryBody, &dictionary); err != nil {
		return model.AdapterResult{}, fmt.Errorf("baidu dictionary decode: %w", err)
	}
	if dictionary.Status != "ok" {
		return model.AdapterResult{}, fmt.Errorf("baidu dictionary status: %s", dictionary.Status)
	}

	first, err := a.fetchList(ctx, "SOCIAL", 20, "")
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := int(first.Data.Total)

	counts := make([]model.CategoryCount, len(dictionary.Data.PostTypes))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(2)
	for i, category := range dictionary.Data.PostTypes {
		i, category := i, category
		group.Go(func() error {
			response, fetchErr := a.fetchList(groupCtx, "SOCIAL", 1, category.Code)
			if fetchErr != nil {
				return fmt.Errorf("baidu category %s: %w", category.Name, fetchErr)
			}
			counts[i] = model.CategoryCount{Name: category.Name, Count: int(response.Data.Total)}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	sum := 0
	rawCategories := make([]model.CategoryCount, 0, len(counts)+1)
	for _, item := range counts {
		rawCategories = append(rawCategories, item)
		sum += item.Count
	}
	if total > sum {
		rawCategories = append(rawCategories, model.CategoryCount{Name: "其他", Count: total - sum})
	}
	rawCategories = sortedMapCountsFromSlice(rawCategories)

	limit := 7
	if len(first.Data.List) < limit {
		limit = len(first.Data.List)
	}
	sampleJobs := make([]model.SampleJob, 0, limit)
	for _, post := range first.Data.List[:limit] {
		rawCategory := strings.TrimSpace(post.PostType)
		if rawCategory == "" {
			rawCategory = "其他"
		}
		published := strings.TrimSpace(post.PublishDate)
		if published == "" {
			published = strings.TrimSpace(post.UpdateDate)
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(post.Name),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    strings.TrimSpace(post.WorkPlace),
			PublishedAt: published,
		})
	}

	return model.AdapterResult{
		TotalJobs:        total,
		RawCategories:    rawCategories,
		RecruitmentTypes: socialRecruitmentTypes(total),
		SampleJobs:       sampleJobs,
	}, nil
}

func (a *BaiduAdapter) fetchList(ctx context.Context, recruitType string, pageSize int, postType string) (baiduListResponse, error) {
	form := url.Values{}
	form.Set("recruitType", recruitType)
	form.Set("pageSize", fmt.Sprintf("%d", pageSize))
	form.Set("curPage", "1")
	form.Set("keyWord", "")
	form.Set("projectType", "")
	if postType != "" {
		form.Set("postType", postType)
	}
	body, err := a.http.Do(ctx, "POST", baiduPosts, []byte(form.Encode()), "application/x-www-form-urlencoded;charset=utf-8", map[string]string{
		"Referer": "https://talent.baidu.com/jobs/social",
		"Origin":  "https://talent.baidu.com",
	})
	if err != nil {
		return baiduListResponse{}, fmt.Errorf("baidu post list: %w", err)
	}
	var response baiduListResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return baiduListResponse{}, fmt.Errorf("baidu post list decode: %w", err)
	}
	if response.Status != "ok" {
		return baiduListResponse{}, fmt.Errorf("baidu post list failed: %s", response.Message)
	}
	return response, nil
}

func sortedMapCountsFromSlice(items []model.CategoryCount) []model.CategoryCount {
	merged := make(map[string]int)
	for _, item := range items {
		merged[item.Name] += item.Count
	}
	return sortedMapCounts(merged)
}
