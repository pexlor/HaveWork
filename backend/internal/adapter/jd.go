package adapter

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"recruitpulse/internal/domain"
	"recruitpulse/internal/model"
)

const (
	jdBaseURL  = "https://zhaopin.jd.com"
	jdPageURL  = jdBaseURL + "/web/job/job_info_list/3"
	jdListURL  = jdBaseURL + "/web/job/job_list"
	jdPageSize = 100
)

type JDAdapter struct {
	http *HTTPClient
}

func NewJDAdapter() *JDAdapter {
	return &JDAdapter{http: NewHTTPClient()}
}

func (a *JDAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "jd",
		Name:      "京东",
		ShortName: "京东",
		Color:     "#e1251b",
		Website:   jdPageURL,
	}
}

type jdJob struct {
	ID                int64  `json:"id"`
	PositionID        int64  `json:"positionId"`
	PositionName      string `json:"positionName"`
	JobType           string `json:"jobType"`
	WorkCity          string `json:"workCity"`
	FormatPublishTime string `json:"formatPublishTime"`
	PublishTime       int64  `json:"publishTime"`
}

func (a *JDAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	jobs := make([]jdJob, 0, 1024)
	seen := make(map[string]bool)
	for page := 1; page <= maxAdapterPages; page++ {
		batch, err := a.fetchPage(ctx, page)
		if err != nil {
			return model.AdapterResult{}, err
		}
		if len(batch) == 0 {
			break
		}
		added := 0
		for _, job := range batch {
			key := jdJobKey(job)
			if key != "" {
				if seen[key] {
					continue
				}
				seen[key] = true
			}
			jobs = append(jobs, job)
			added++
		}
		if added == 0 || len(batch) < jdPageSize {
			break
		}
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	for _, job := range jobs {
		category := strings.TrimSpace(job.JobType)
		if category == "" {
			category = "其他"
		}
		categoryCounts[category]++
		if location := strings.TrimSpace(job.WorkCity); location != "" {
			locationCounts[location]++
		}
	}

	limit := 8
	if len(jobs) < limit {
		limit = len(jobs)
	}
	sampleJobs := make([]model.SampleJob, 0, limit)
	for _, job := range jobs[:limit] {
		rawCategory := strings.TrimSpace(job.JobType)
		if rawCategory == "" {
			rawCategory = "其他"
		}
		published := strings.TrimSpace(job.FormatPublishTime)
		if published == "" {
			published = dateFromMillis(job.PublishTime, now.Location())
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.PositionName),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    strings.TrimSpace(job.WorkCity),
			PublishedAt: published,
		})
	}

	return model.AdapterResult{
		TotalJobs:        len(jobs),
		RawCategories:    sortedMapCounts(categoryCounts),
		RecruitmentTypes: socialRecruitmentTypes(len(jobs)),
		Locations:        domain.SortedTopLocations(sortedMapCounts(locationCounts), 8),
		SampleJobs:       sampleJobs,
	}, nil
}

func (a *JDAdapter) fetchPage(ctx context.Context, page int) ([]jdJob, error) {
	form := url.Values{}
	form.Set("pageIndex", strconv.Itoa(page))
	form.Set("pageSize", strconv.Itoa(jdPageSize))
	form.Set("workCityJson", "[]")
	form.Set("jobTypeJson", "[]")
	form.Set("jobSearch", "")
	form.Set("depTypeJson", "[]")
	body, err := a.http.Do(ctx, "POST", jdListURL, []byte(form.Encode()), "application/x-www-form-urlencoded; charset=UTF-8", map[string]string{
		"X-Requested-With": "XMLHttpRequest",
		"Referer":          jdPageURL,
		"Origin":           jdBaseURL,
	})
	if err != nil {
		return nil, fmt.Errorf("jd page %d: %w", page, err)
	}
	var jobs []jdJob
	if err := json.Unmarshal(body, &jobs); err != nil {
		return nil, fmt.Errorf("jd page %d decode: %w", page, err)
	}
	return jobs, nil
}

func jdJobKey(job jdJob) string {
	id := job.ID
	if id == 0 {
		id = job.PositionID
	}
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}
