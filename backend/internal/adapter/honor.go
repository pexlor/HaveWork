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
	honorBaseURL   = "https://career.honor.com"
	honorSiteKey   = "SU5ff669649b0d78e6f4296c9a"
	honorPageURL   = honorBaseURL + "/" + honorSiteKey + "/pb/social.html"
	honorListURL   = honorBaseURL + "/wecruit/positionInfo/listPosition/" + honorSiteKey
	honorDetailURL = honorBaseURL + "/" + honorSiteKey + "/pb/posDetail.html"
	honorPageSize  = 15
)

// HonorAdapter reads Honor's public Beisen social recruitment page API.
type HonorAdapter struct {
	http *HTTPClient
}

func NewHonorAdapter() *HonorAdapter {
	return &HonorAdapter{http: NewHTTPClient()}
}

func (a *HonorAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "honor",
		Name:      "荣耀",
		ShortName: "荣耀",
		Color:     "#146cff",
		Website:   honorPageURL,
	}
}

type honorJob struct {
	PostID       string `json:"postId"`
	PostName     string `json:"postName"`
	PostType     string `json:"postType"`
	PostTypeName string `json:"postTypeName"`
	WorkPlaceStr string `json:"workPlaceStr"`
	PublishDate  string `json:"publishDate"`
	WorkTypeStr  string `json:"workTypeStr"`
}

type honorResponse struct {
	Data struct {
		PageForm struct {
			TotalPage   int        `json:"totalPage"`
			PageSize    int        `json:"pageSize"`
			CurrentPage int        `json:"currentPage"`
			DataCount   int        `json:"dataCount"`
			PageData    []honorJob `json:"pageData"`
		} `json:"pageForm"`
	} `json:"data"`
}

func (a *HonorAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.fetchPage(ctx, 1)
	if err != nil {
		return model.AdapterResult{}, err
	}
	pageForm := first.Data.PageForm
	if pageForm.TotalPage == 0 && pageForm.DataCount == 0 && len(pageForm.PageData) == 0 {
		return model.AdapterResult{}, fmt.Errorf("honor page 1 returned no jobs")
	}

	total := pageForm.DataCount
	pages := pageForm.TotalPage
	if pages <= 0 {
		pages = pageTotal(total, honorPageSize)
	}
	if pages > maxAdapterPages {
		pages = maxAdapterPages
	}
	if pages < 1 {
		pages = 1
	}
	pageJobs := make([][]honorJob, pages)
	pageJobs[0] = pageForm.PageData

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for page := 2; page <= pages; page++ {
		page := page
		group.Go(func() error {
			response, fetchErr := a.fetchPage(groupCtx, page)
			if fetchErr != nil {
				return fetchErr
			}
			pageJobs[page-1] = response.Data.PageForm.PageData
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	jobs := make([]honorJob, 0, total)
	seen := make(map[string]bool)
	for _, pageList := range pageJobs {
		for _, job := range pageList {
			if id := strings.TrimSpace(job.PostID); id != "" {
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			jobs = append(jobs, job)
			categoryCounts[honorJobCategory(job)]++
			for _, place := range honorPlaces(job) {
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
		rawCategory := honorJobCategory(job)
		jobURL := ""
		if postID := strings.TrimSpace(job.PostID); postID != "" {
			params := url.Values{}
			params.Set("postid", postID)
			if postType := strings.TrimSpace(job.PostType); postType != "" {
				params.Set("posttype", postType)
			}
			params.Set("recruitType", "2")
			jobURL = honorDetailURL + "?" + params.Encode()
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.PostName),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    joinFirst(honorPlaces(job), 2, " / "),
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

func honorJobCategory(job honorJob) string {
	category := strings.TrimSpace(job.PostTypeName)
	if category == "" {
		category = "其他"
	}
	return category
}

func honorPlaces(job honorJob) []string {
	return uniqueStrings(splitLocationText(job.WorkPlaceStr))
}

func (a *HonorAdapter) fetchPage(ctx context.Context, page int) (honorResponse, error) {
	query := url.Values{}
	query.Set("iSaJAx", "isAjax")
	query.Set("request_locale", "zh_CN")
	query.Set("isFrompb", "true")
	query.Set("recruitType", "2")
	query.Set("pageSize", strconv.Itoa(honorPageSize))
	query.Set("currentPage", strconv.Itoa(page))

	responseBody, err := a.http.Do(ctx, "POST", honorListURL+"?"+query.Encode(), []byte("{}"), "application/json", map[string]string{
		"Referer": honorPageURL,
	})
	if err != nil {
		return honorResponse{}, fmt.Errorf("honor page %d: %w", page, err)
	}
	var response honorResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return honorResponse{}, fmt.Errorf("honor page %d decode: %w", page, err)
	}
	return response, nil
}
