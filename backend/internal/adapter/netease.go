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
	neteaseBaseURL  = "https://hr.163.com"
	neteasePageURL  = neteaseBaseURL + "/job-list.html"
	neteaseListURL  = neteaseBaseURL + "/api/hr163/position/queryPage"
	neteasePageSize = 100
)

type NetEaseAdapter struct {
	http *HTTPClient
}

func NewNetEaseAdapter() *NetEaseAdapter {
	return &NetEaseAdapter{http: NewHTTPClient()}
}

func (a *NetEaseAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "netease",
		Name:      "网易",
		ShortName: "网易",
		Color:     "#c20c0c",
		Website:   neteasePageURL,
	}
}

type neteaseJob struct {
	ID                int64    `json:"id"`
	Name              string   `json:"name"`
	WorkType          string   `json:"workType"`
	FirstPostTypeName string   `json:"firstPostTypeName"`
	WorkPlaceNameList []string `json:"workPlaceNameList"`
	UpdateTime        int64    `json:"updateTime"`
}

type neteaseResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		Pages int          `json:"pages"`
		Total int          `json:"total"`
		List  []neteaseJob `json:"list"`
	} `json:"data"`
}

func (a *NetEaseAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	first, err := a.fetchPage(ctx, 1)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := first.Data.Total
	if total > 0 && len(first.Data.List) == 0 {
		return model.AdapterResult{}, fmt.Errorf("netease page 1 returned no jobs for total %d", total)
	}
	pages := first.Data.Pages
	if pages < 1 {
		pages = pageTotal(total, neteasePageSize)
	}
	if pages > maxAdapterPages {
		pages = maxAdapterPages
	}
	pageLists := make([][]neteaseJob, pages)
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
	recruitmentTypes := make(map[string]int)
	jobs := make([]neteaseJob, 0, total)
	for _, pageJobs := range pageLists {
		for _, job := range pageJobs {
			jobs = append(jobs, job)
			category := strings.TrimSpace(job.FirstPostTypeName)
			if category == "" {
				category = "其他"
			}
			categoryCounts[category]++
			for _, location := range uniqueStrings(job.WorkPlaceNameList) {
				locationCounts[location]++
			}
			if strings.TrimSpace(job.WorkType) == "1" {
				recruitmentTypes["实习"]++
			} else {
				recruitmentTypes["社招"]++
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
		rawCategory := strings.TrimSpace(job.FirstPostTypeName)
		if rawCategory == "" {
			rawCategory = "其他"
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.Name),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    joinFirst(job.WorkPlaceNameList, 2, " / "),
			PublishedAt: dateFromMillis(job.UpdateTime, now.Location()),
			URL:         neteaseBaseURL + "/job-detail.html?id=" + strconv.FormatInt(job.ID, 10),
		})
	}

	return model.AdapterResult{
		TotalJobs:        total,
		RawCategories:    sortedMapCounts(categoryCounts),
		RecruitmentTypes: recruitmentTypesOrNil(recruitmentTypes),
		Locations:        domain.SortedTopLocations(sortedMapCounts(locationCounts), 8),
		SampleJobs:       sampleJobs,
	}, nil
}

func (a *NetEaseAdapter) fetchPage(ctx context.Context, page int) (neteaseResponse, error) {
	payload := map[string]int{
		"currentPage": page,
		"pageSize":    neteasePageSize,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return neteaseResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", neteaseListURL, body, "application/json", map[string]string{
		"Referer": neteasePageURL,
		"Origin":  neteaseBaseURL,
	})
	if err != nil {
		return neteaseResponse{}, fmt.Errorf("netease page %d: %w", page, err)
	}
	var response neteaseResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return neteaseResponse{}, fmt.Errorf("netease page %d decode: %w", page, err)
	}
	if response.Code != 200 {
		return neteaseResponse{}, fmt.Errorf("netease page %d code %d: %s", page, response.Code, response.Msg)
	}
	return response, nil
}
