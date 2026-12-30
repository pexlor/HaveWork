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

const (
	dewuBaseURL  = "https://careers.dewu.com"
	dewuPageURL  = dewuBaseURL + "/index/position/list"
	dewuListURL  = dewuBaseURL + "/api/v1/search/job/posts"
	dewuPageSize = 10
)

type DewuAdapter struct {
	http *HTTPClient
}

func NewDewuAdapter() *DewuAdapter {
	return &DewuAdapter{http: NewHTTPClient()}
}

func (a *DewuAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "dewu",
		Name:      "得物",
		ShortName: "得物",
		Color:     "#00b8a9",
		Website:   dewuPageURL,
	}
}

type dewuNamed struct {
	Name string `json:"name"`
}

type dewuRecruitType struct {
	Name   string     `json:"name"`
	Parent *dewuNamed `json:"parent"`
}

type dewuJob struct {
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	JobCategory *dewuNamed       `json:"job_category"`
	JobFunction *dewuNamed       `json:"job_function"`
	PublishTime int64            `json:"publish_time"`
	CityList    []dewuNamed      `json:"city_list"`
	RecruitType *dewuRecruitType `json:"recruit_type"`
}

type dewuResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Count       int       `json:"count"`
		JobPostList []dewuJob `json:"job_post_list"`
	} `json:"data"`
}

func (a *DewuAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.fetchPage(ctx, 0)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := first.Data.Count
	if total > 0 && len(first.Data.JobPostList) == 0 {
		return model.AdapterResult{}, fmt.Errorf("dewu offset 0 returned no jobs for total %d", total)
	}
	pages := pageTotal(total, dewuPageSize)
	pageLists := make([][]dewuJob, pages)
	pageLists[0] = first.Data.JobPostList

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(2)
	for page := 1; page < pages; page++ {
		page := page
		group.Go(func() error {
			response, fetchErr := a.fetchPage(groupCtx, page*dewuPageSize)
			if fetchErr != nil {
				return fetchErr
			}
			pageLists[page] = response.Data.JobPostList
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	recruitmentTypes := make(map[string]int)
	jobs := make([]dewuJob, 0, total)
	seen := make(map[string]bool)
	for _, pageJobs := range pageLists {
		for _, job := range pageJobs {
			if job.ID != "" {
				if seen[job.ID] {
					continue
				}
				seen[job.ID] = true
			}
			jobs = append(jobs, job)
			category := dewuJobCategory(job)
			categoryCounts[category]++
			for _, city := range job.CityList {
				name := strings.TrimSpace(city.Name)
				if name != "" {
					locationCounts[name]++
				}
			}
			recruitmentType := dewuRecruitmentType(job)
			if recruitmentType != "" {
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
		rawCategory := dewuJobCategory(job)
		cities := make([]string, 0, len(job.CityList))
		for _, city := range job.CityList {
			cities = append(cities, city.Name)
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.Title),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    joinFirst(cities, 2, " / "),
			PublishedAt: dateFromMillis(job.PublishTime, now.Location()),
		})
	}

	if len(recruitmentTypes) == 0 {
		recruitmentTypes = nil
	}
	return model.AdapterResult{
		TotalJobs:        total,
		RawCategories:    sortedMapCounts(categoryCounts),
		RecruitmentTypes: recruitmentTypes,
		Locations:        domain.SortedTopLocations(sortedMapCounts(locationCounts), 8),
		SampleJobs:       sampleJobs,
	}, nil
}

func (a *DewuAdapter) fetchPage(ctx context.Context, offset int) (dewuResponse, error) {
	query := url.Values{}
	query.Set("keyword", "")
	query.Set("limit", strconv.Itoa(dewuPageSize))
	query.Set("offset", strconv.Itoa(offset))
	query.Set("job_category_id_list", "")
	query.Set("tag_id_list", "")
	query.Set("location_code_list", "")
	query.Set("subject_id_list", "")
	query.Set("recruitment_id_list", "")
	query.Set("portal_type", "6")
	query.Set("job_function_id_list", "")
	query.Set("storefront_id_list", "")
	query.Set("portal_entrance", "1")
	payload := map[string]any{
		"keyword":              "",
		"limit":                dewuPageSize,
		"offset":               offset,
		"job_category_id_list": []string{},
		"tag_id_list":          []string{},
		"location_code_list":   []string{},
		"subject_id_list":      []string{},
		"recruitment_id_list":  []string{},
		"portal_type":          6,
		"job_function_id_list": []string{},
		"storefront_id_list":   []string{},
		"portal_entrance":      1,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return dewuResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", dewuListURL+"?"+query.Encode(), body, "application/json", map[string]string{
		"Referer":         dewuPageURL,
		"Origin":          dewuBaseURL,
		"website-path":    "index",
		"portal-channel":  "saas-career",
		"portal-platform": "pc",
	})
	if err != nil {
		return dewuResponse{}, fmt.Errorf("dewu offset %d: %w", offset, err)
	}
	var response dewuResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return dewuResponse{}, fmt.Errorf("dewu offset %d decode: %w", offset, err)
	}
	if response.Code != 0 {
		return dewuResponse{}, fmt.Errorf("dewu offset %d code %d: %s", offset, response.Code, response.Message)
	}
	return response, nil
}

func dewuJobCategory(job dewuJob) string {
	if job.JobFunction != nil && strings.TrimSpace(job.JobFunction.Name) != "" {
		name := strings.TrimSpace(job.JobFunction.Name)
		if name != "实习专区" && name != "商品研究中心" && name != "POIZON GLOBAL" {
			return name
		}
	}
	if job.JobCategory != nil && strings.TrimSpace(job.JobCategory.Name) != "" {
		name := strings.TrimSpace(job.JobCategory.Name)
		if name != "互联网 / 电子 / 网游" {
			return name
		}
	}
	if category := domain.NormalizeCategory(job.Title); category != "其他" {
		return category
	}
	if job.JobFunction != nil && strings.TrimSpace(job.JobFunction.Name) != "" {
		return strings.TrimSpace(job.JobFunction.Name)
	}
	if job.JobCategory != nil && strings.TrimSpace(job.JobCategory.Name) != "" {
		return strings.TrimSpace(job.JobCategory.Name)
	}
	return "其他"
}

func dewuRecruitmentType(job dewuJob) string {
	if job.RecruitType == nil {
		return ""
	}
	if job.RecruitType.Parent != nil && strings.TrimSpace(job.RecruitType.Parent.Name) != "" {
		return strings.TrimSpace(job.RecruitType.Parent.Name)
	}
	return strings.TrimSpace(job.RecruitType.Name)
}
