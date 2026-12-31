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
	ztePageURL   = "https://job.zte.com.cn/cn/"
	zteListURL   = "https://api.mokahr.com/api-platform/v1/jobs/zte"
	zteDetailURL = "https://app.mokahr.com/social-recruitment/zte/47588#/job/"
	ztePageSize  = 100
)

// ZTEAdapter reads ZTE's public Moka social recruitment API.
type ZTEAdapter struct {
	http *HTTPClient
}

func NewZTEAdapter() *ZTEAdapter {
	return &ZTEAdapter{http: NewHTTPClient()}
}

func (a *ZTEAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "zte",
		Name:      "中兴通讯",
		ShortName: "中兴",
		Color:     "#0066cc",
		Website:   ztePageURL,
	}
}

type zteLocation struct {
	Province string  `json:"province"`
	City     *string `json:"city"`
	Address  string  `json:"address"`
}

type zteNamed struct {
	Name string `json:"name"`
}

type zteJob struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	PublishedAt string        `json:"publishedAt"`
	UpdatedAt   string        `json:"updatedAt"`
	Commitment  string        `json:"commitment"`
	Locations   []zteLocation `json:"locations"`
	Zhineng     *zteNamed     `json:"zhineng"`
}

type zteResponse struct {
	Code  flexInt  `json:"code"`
	Total flexInt  `json:"total"`
	Jobs  []zteJob `json:"jobs"`
}

func (a *ZTEAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.fetchPage(ctx, 0)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := int(first.Total)
	if total > 0 && len(first.Jobs) == 0 {
		return model.AdapterResult{}, fmt.Errorf("zte offset 0 returned no jobs for total %d", total)
	}

	pages := pageTotal(total, ztePageSize)
	pageJobs := make([][]zteJob, pages)
	pageJobs[0] = first.Jobs

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(2)
	for page := 1; page < pages; page++ {
		offset := page * ztePageSize
		page := page
		group.Go(func() error {
			response, fetchErr := a.fetchPage(groupCtx, offset)
			if fetchErr != nil {
				return fetchErr
			}
			pageJobs[page] = response.Jobs
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	jobs := make([]zteJob, 0, total)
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
			categoryCounts[zteJobCategory(job)]++
			for _, place := range ztePlaces(job) {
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
		rawCategory := zteJobCategory(job)
		jobURL := ""
		if id := strings.TrimSpace(job.ID); id != "" {
			jobURL = zteDetailURL + id
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.Title),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    joinFirst(ztePlaces(job), 2, " / "),
			PublishedAt: dateFromText(job.PublishedAt, now.Location()),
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

func zteJobCategory(job zteJob) string {
	if job.Zhineng != nil {
		if category := strings.TrimSpace(job.Zhineng.Name); category != "" {
			return category
		}
	}
	return "其他"
}

func ztePlaces(job zteJob) []string {
	places := make([]string, 0, len(job.Locations))
	for _, location := range job.Locations {
		place := ""
		if location.City != nil {
			place = strings.TrimSpace(*location.City)
		}
		if place == "" {
			place = strings.TrimSpace(location.Province)
		}
		if place == "" {
			place = strings.TrimSpace(location.Address)
		}
		places = append(places, place)
	}
	return uniqueStrings(places)
}

func (a *ZTEAdapter) fetchPage(ctx context.Context, offset int) (zteResponse, error) {
	query := url.Values{}
	query.Set("mode", "social")
	query.Set("siteId", "47588")
	query.Set("limit", strconv.Itoa(ztePageSize))
	query.Set("offset", strconv.Itoa(offset))

	responseBody, err := a.http.Do(ctx, "GET", zteListURL+"?"+query.Encode(), nil, "", nil)
	if err != nil {
		return zteResponse{}, fmt.Errorf("zte offset %d: %w", offset, err)
	}
	var response zteResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return zteResponse{}, fmt.Errorf("zte offset %d decode: %w", offset, err)
	}
	if response.Code != 0 {
		return zteResponse{}, fmt.Errorf("zte offset %d code %d", offset, int(response.Code))
	}
	return response, nil
}
