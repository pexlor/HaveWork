package adapter

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"recruitpulse/internal/domain"
	"recruitpulse/internal/model"
)

const tencentQueryURL = "https://careers.tencent.com/tencentcareer/api/post/Query"

// TencentAdapter reads Tencent Careers' public post query API.
type TencentAdapter struct {
	http *HTTPClient
}

func NewTencentAdapter() *TencentAdapter {
	return &TencentAdapter{http: NewHTTPClient()}
}

func (a *TencentAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "tencent",
		Name:      "腾讯",
		ShortName: "腾讯",
		Color:     "#2b7fff",
		Website:   "https://careers.tencent.com/search.html",
	}
}

type tencentPost struct {
	PostID          string `json:"PostId"`
	RecruitPostName string `json:"RecruitPostName"`
	CategoryName    string `json:"CategoryName"`
	BGName          string `json:"BGName"`
	LocationName    string `json:"LocationName"`
	LastUpdateTime  string `json:"LastUpdateTime"`
	PostURL         string `json:"PostURL"`
}

type tencentResponse struct {
	Code int `json:"Code"`
	Data struct {
		Count int           `json:"Count"`
		Posts []tencentPost `json:"Posts"`
	} `json:"Data"`
}

func (a *TencentAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.fetchPage(ctx, now, 1, 100)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := first.Data.Count
	pageCount := (total + 99) / 100
	if pageCount < 1 {
		pageCount = 1
	}

	pages := make([][]tencentPost, pageCount)
	pages[0] = first.Data.Posts
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for page := 2; page <= pageCount; page++ {
		page := page
		group.Go(func() error {
			response, fetchErr := a.fetchPage(groupCtx, now, page, 100)
			if fetchErr != nil {
				return fetchErr
			}
			pages[page-1] = response.Data.Posts
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	posts := make([]tencentPost, 0, total)
	for _, pagePosts := range pages {
		for _, post := range pagePosts {
			posts = append(posts, post)
			category := strings.TrimSpace(post.CategoryName)
			if category == "" {
				category = "其他"
			}
			categoryCounts[category]++
			if location := strings.TrimSpace(post.LocationName); location != "" {
				locationCounts[location]++
			}
		}
	}

	rawCategories := sortedMapCounts(categoryCounts)
	locations := domain.SortedTopLocations(sortedMapCounts(locationCounts), 8)
	sampleLimit := 8
	if len(posts) < sampleLimit {
		sampleLimit = len(posts)
	}
	sampleJobs := make([]model.SampleJob, 0, sampleLimit)
	for _, post := range posts[:sampleLimit] {
		rawCategory := strings.TrimSpace(post.CategoryName)
		if rawCategory == "" {
			rawCategory = "其他"
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(post.RecruitPostName),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    strings.TrimSpace(post.LocationName),
			PublishedAt: strings.TrimSpace(post.LastUpdateTime),
			URL:         strings.Replace(strings.TrimSpace(post.PostURL), "http://", "https://", 1),
		})
	}

	if len(posts) > 0 {
		total = len(posts)
	}
	return model.AdapterResult{
		TotalJobs:     total,
		RawCategories: rawCategories,
		Locations:     locations,
		SampleJobs:    sampleJobs,
	}, nil
}

func (a *TencentAdapter) fetchPage(ctx context.Context, now time.Time, page, pageSize int) (tencentResponse, error) {
	query := url.Values{}
	query.Set("timestamp", strconv.FormatInt(now.UnixMilli(), 10))
	query.Set("countryId", "1")
	query.Set("cityId", "")
	query.Set("bgIds", "")
	query.Set("productId", "")
	query.Set("categoryId", "")
	query.Set("parentCategoryId", "")
	query.Set("attrId", "")
	query.Set("keyword", "")
	query.Set("pageIndex", strconv.Itoa(page))
	query.Set("pageSize", strconv.Itoa(pageSize))
	query.Set("language", "zh-cn")
	query.Set("area", "cn")

	body, err := a.http.Do(ctx, "GET", tencentQueryURL+"?"+query.Encode(), nil, "", map[string]string{
		"Referer": "https://careers.tencent.com/search.html",
		"Origin":  "https://careers.tencent.com",
	})
	if err != nil {
		return tencentResponse{}, fmt.Errorf("tencent page %d: %w", page, err)
	}
	var response tencentResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return tencentResponse{}, fmt.Errorf("tencent page %d decode: %w", page, err)
	}
	if response.Code != 200 {
		return tencentResponse{}, fmt.Errorf("tencent page %d: unexpected code %d", page, response.Code)
	}
	return response, nil
}

func sortedMapCounts(values map[string]int) []model.CategoryCount {
	out := make([]model.CategoryCount, 0, len(values))
	for name, count := range values {
		if count > 0 {
			out = append(out, model.CategoryCount{Name: name, Count: count})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}
