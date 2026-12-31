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
	oppoBaseURL  = "https://career.oppo.com"
	oppoPageURL  = oppoBaseURL + "/official/oppo/recruitment/post?recruitType=SOCIAL-RECRUITMENT"
	oppoListURL  = oppoBaseURL + "/ats-candidate-api/open-api/position/queryPositionList"
	oppoDictURL  = oppoBaseURL + "/ats-candidate-api/open-api/enum/dictionaries?dictTypes=JOB-TYPE"
	oppoTenantID = "1000"
	oppoPageSize = 100
)

// OPPOAdapter reads OPPO's public social recruitment API.
type OPPOAdapter struct {
	http *HTTPClient
}

func NewOPPOAdapter() *OPPOAdapter {
	return &OPPOAdapter{http: NewHTTPClient()}
}

func (a *OPPOAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "oppo",
		Name:      "OPPO",
		ShortName: "OPPO",
		Color:     "#009b4c",
		Website:   oppoPageURL,
	}
}

type oppoJob struct {
	PositionID      string `json:"positionId"`
	PublishName     string `json:"publishName"`
	JobName         string `json:"jobName"`
	WorkCityName    string `json:"workCityName"`
	JobType         string `json:"jobType"`
	PublishDate     string `json:"publishDate"`
	RecruitTypeName string `json:"recruitTypeName"`
}

type oppoResponse struct {
	Code any `json:"code"`
	Data struct {
		Total flexInt   `json:"total"`
		Pages flexInt   `json:"pages"`
		List  []oppoJob `json:"list"`
	} `json:"data"`
}

type oppoDictionaryEntry struct {
	DictValue  string `json:"dictValue"`
	DictName   string `json:"dictName"`
	DictNameCn string `json:"dictNameCn"`
}

type oppoDictionaryResponse struct {
	Code any                   `json:"code"`
	Data []oppoDictionaryEntry `json:"data"`
}

func (a *OPPOAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	typeNames := make(map[string]string)
	dictCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	if mapping, err := a.fetchTypeDictionary(dictCtx); err == nil {
		typeNames = mapping
	}
	cancel()

	first, err := a.fetchPage(ctx, 1)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := int(first.Data.Total)
	if total > 0 && len(first.Data.List) == 0 {
		return model.AdapterResult{}, fmt.Errorf("oppo page 1 returned no jobs for total %d", total)
	}

	pages := pageTotal(total, oppoPageSize)
	if responsePages := int(first.Data.Pages); responsePages > 0 && responsePages < pages {
		pages = responsePages
	}
	pageJobs := make([][]oppoJob, pages)
	pageJobs[0] = first.Data.List

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for page := 2; page <= pages; page++ {
		page := page
		group.Go(func() error {
			response, fetchErr := a.fetchPage(groupCtx, page)
			if fetchErr != nil {
				return fetchErr
			}
			pageJobs[page-1] = response.Data.List
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	jobs := make([]oppoJob, 0, total)
	seen := make(map[string]bool)
	for _, pageList := range pageJobs {
		for _, job := range pageList {
			if id := strings.TrimSpace(job.PositionID); id != "" {
				if seen[id] {
					continue
				}
				seen[id] = true
			}
			jobs = append(jobs, job)
			categoryCounts[oppoJobCategory(job, typeNames)]++
			if city := strings.TrimSpace(job.WorkCityName); city != "" {
				locationCounts[city]++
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
		rawCategory := oppoJobCategory(job, typeNames)
		title := strings.TrimSpace(job.PublishName)
		if title == "" {
			title = strings.TrimSpace(job.JobName)
		}
		jobURL := ""
		if id := strings.TrimSpace(job.PositionID); id != "" {
			jobURL = oppoBaseURL + "/official/oppo/recruitment/post/" + id
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       title,
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    strings.TrimSpace(job.WorkCityName),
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

func oppoJobCategory(job oppoJob, typeNames map[string]string) string {
	category := strings.TrimSpace(job.JobType)
	if mapped := strings.TrimSpace(typeNames[category]); mapped != "" {
		category = mapped
	}
	if category == "" {
		category = "其他"
	}
	return category
}

func oppoCodeOK(code any) bool {
	return strings.TrimSpace(fmt.Sprint(code)) == "0"
}

func oppoHeaders() map[string]string {
	return map[string]string{
		"Tenant-Id": oppoTenantID,
		"Origin":    oppoBaseURL,
		"Referer":   oppoPageURL,
	}
}

func (a *OPPOAdapter) fetchPage(ctx context.Context, page int) (oppoResponse, error) {
	payload := map[string]any{
		"pageNum":          page,
		"pageSize":         oppoPageSize,
		"publishName":      "",
		"workCityCodeList": []string{},
		"jobTypeList":      []string{},
		"recruitTypeList":  []string{"SOCIAL-RECRUITMENT"},
		"shareId":          "",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return oppoResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", oppoListURL, body, "application/json", oppoHeaders())
	if err != nil {
		return oppoResponse{}, fmt.Errorf("oppo page %d: %w", page, err)
	}
	var response oppoResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return oppoResponse{}, fmt.Errorf("oppo page %d decode: %w", page, err)
	}
	if !oppoCodeOK(response.Code) {
		return oppoResponse{}, fmt.Errorf("oppo page %d code %v", page, response.Code)
	}
	return response, nil
}

func (a *OPPOAdapter) fetchTypeDictionary(ctx context.Context) (map[string]string, error) {
	responseBody, err := a.http.Do(ctx, "GET", oppoDictURL, nil, "", oppoHeaders())
	if err != nil {
		return nil, fmt.Errorf("oppo dictionary: %w", err)
	}
	var response oppoDictionaryResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return nil, fmt.Errorf("oppo dictionary decode: %w", err)
	}
	if !oppoCodeOK(response.Code) {
		return nil, fmt.Errorf("oppo dictionary code %v", response.Code)
	}
	mapping := make(map[string]string, len(response.Data))
	for _, entry := range response.Data {
		value := strings.TrimSpace(entry.DictValue)
		if value == "" {
			continue
		}
		name := strings.TrimSpace(entry.DictNameCn)
		if name == "" {
			name = strings.TrimSpace(entry.DictName)
		}
		if name == "" {
			name = value
		}
		mapping[value] = name
	}
	return mapping, nil
}
