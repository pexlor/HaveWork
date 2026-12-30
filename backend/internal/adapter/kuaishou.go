package adapter

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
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

const (
	kuaishouBaseURL       = "https://zhaopin.kuaishou.cn/recruit/e"
	kuaishouPositionPage  = kuaishouBaseURL + "/#/official/social/?workLocationCode=domestic"
	kuaishouListURL       = kuaishouBaseURL + "/api/v1/open/positions/simple"
	kuaishouDictionaryURL = kuaishouBaseURL + "/api/v1/dictionary/batch"
	kuaishouSecret        = "652f962a-0575-4575-98d2-f04e2291bee2"
	kuaishouPageSize      = 100
)

type KuaishouAdapter struct {
	http *HTTPClient
}

func NewKuaishouAdapter() *KuaishouAdapter {
	return &KuaishouAdapter{http: NewHTTPClient()}
}

func (a *KuaishouAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "kuaishou",
		Name:      "快手",
		ShortName: "快手",
		Color:     "#ff4d00",
		Website:   kuaishouPositionPage,
	}
}

type kuaishouDictionaryItem struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type kuaishouDictionaryResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Result  struct {
		WorkLocation     []kuaishouDictionaryItem `json:"workLocation"`
		PositionCategory []kuaishouDictionaryItem `json:"positionCategory"`
	} `json:"result"`
}

type kuaishouJob struct {
	ID                   int64    `json:"id"`
	Name                 string   `json:"name"`
	PositionCategoryCode string   `json:"positionCategoryCode"`
	WorkLocationCode     string   `json:"workLocationCode"`
	WorkLocationsCode    []string `json:"workLocationsCode"`
	UpdateTime           string   `json:"updateTime"`
}

type kuaishouListResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Result  struct {
		Total int           `json:"total"`
		List  []kuaishouJob `json:"list"`
	} `json:"result"`
}

func (a *KuaishouAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	dictionary, err := a.fetchDictionary(ctx)
	if err != nil {
		return model.AdapterResult{}, err
	}
	categoryNames := make(map[string]string, len(dictionary.Result.PositionCategory))
	for _, item := range dictionary.Result.PositionCategory {
		categoryNames[item.Code] = strings.TrimSpace(item.Name)
	}
	locationNames := make(map[string]string, len(dictionary.Result.WorkLocation))
	for _, item := range dictionary.Result.WorkLocation {
		locationNames[item.Code] = strings.TrimSpace(item.Name)
	}

	first, err := a.fetchPage(ctx, 1)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := first.Result.Total
	if total > 0 && len(first.Result.List) == 0 {
		return model.AdapterResult{}, fmt.Errorf("kuaishou page 1 returned no jobs for total %d", total)
	}
	pages := pageTotal(total, kuaishouPageSize)
	pageLists := make([][]kuaishouJob, pages)
	pageLists[0] = first.Result.List

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for page := 2; page <= pages; page++ {
		page := page
		group.Go(func() error {
			response, fetchErr := a.fetchPage(groupCtx, page)
			if fetchErr != nil {
				return fetchErr
			}
			pageLists[page-1] = response.Result.List
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	categoryCounts := make(map[string]int)
	locationCounts := make(map[string]int)
	jobs := make([]kuaishouJob, 0, total)
	for _, pageJobs := range pageLists {
		for _, job := range pageJobs {
			jobs = append(jobs, job)
			category := strings.TrimSpace(categoryNames[job.PositionCategoryCode])
			if category == "" {
				category = strings.TrimSpace(job.PositionCategoryCode)
			}
			if category == "" {
				category = "其他"
			}
			categoryCounts[category]++

			codes := job.WorkLocationsCode
			if len(codes) == 0 && strings.TrimSpace(job.WorkLocationCode) != "" {
				codes = []string{job.WorkLocationCode}
			}
			for _, code := range uniqueStrings(codes) {
				name := strings.TrimSpace(locationNames[code])
				if name == "" {
					name = code
				}
				locationCounts[name]++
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
		rawCategory := strings.TrimSpace(categoryNames[job.PositionCategoryCode])
		if rawCategory == "" {
			rawCategory = strings.TrimSpace(job.PositionCategoryCode)
		}
		if rawCategory == "" {
			rawCategory = "其他"
		}
		locations := job.WorkLocationsCode
		if len(locations) == 0 && strings.TrimSpace(job.WorkLocationCode) != "" {
			locations = []string{job.WorkLocationCode}
		}
		locationValues := make([]string, 0, len(locations))
		for _, code := range locations {
			name := strings.TrimSpace(locationNames[code])
			if name == "" {
				name = code
			}
			locationValues = append(locationValues, name)
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.Name),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    joinFirst(locationValues, 2, " / "),
			PublishedAt: dateFromText(job.UpdateTime, now.Location()),
			URL:         kuaishouBaseURL + "/#/official/social/job-info/" + strconv.FormatInt(job.ID, 10),
		})
	}

	recruitmentTypes := map[string]int{}
	if total > 0 {
		recruitmentTypes["社招"] = total
	}
	return model.AdapterResult{
		TotalJobs:        total,
		RawCategories:    sortedMapCounts(categoryCounts),
		RecruitmentTypes: recruitmentTypes,
		Locations:        domain.SortedTopLocations(sortedMapCounts(locationCounts), 8),
		SampleJobs:       sampleJobs,
	}, nil
}

func (a *KuaishouAdapter) fetchDictionary(ctx context.Context) (kuaishouDictionaryResponse, error) {
	headers := map[string]string{"Referer": kuaishouBaseURL + "/"}
	body, err := a.http.Do(ctx, "GET", kuaishouDictionaryURL+"?types=workLocation,positionCategory", nil, "", headers)
	if err != nil {
		return kuaishouDictionaryResponse{}, fmt.Errorf("kuaishou dictionary: %w", err)
	}
	var response kuaishouDictionaryResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return kuaishouDictionaryResponse{}, fmt.Errorf("kuaishou dictionary decode: %w", err)
	}
	if response.Code != 0 {
		return kuaishouDictionaryResponse{}, fmt.Errorf("kuaishou dictionary code %d: %s", response.Code, response.Message)
	}
	return response, nil
}

func (a *KuaishouAdapter) fetchPage(ctx context.Context, page int) (kuaishouListResponse, error) {
	params := url.Values{}
	params.Set("pageNum", strconv.Itoa(page))
	params.Set("pageSize", strconv.Itoa(kuaishouPageSize))
	params.Set("positionNatureCode", "C001")
	params.Set("recruitProject", "socialr")
	params.Set("workLocationCode", "domestic")
	canonical := kuaishouCanonicalQuery(params)
	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	mac := hmac.New(sha256.New, []byte(kuaishouSecret))
	_, _ = mac.Write([]byte(timestamp + canonical + kuaishouSecret))
	headers := map[string]string{
		"Referer":       kuaishouBaseURL + "/",
		"sign":          hex.EncodeToString(mac.Sum(nil)),
		"signTimestamp": timestamp,
	}
	body, err := a.http.Do(ctx, "GET", kuaishouListURL+"?"+canonical, nil, "", headers)
	if err != nil {
		return kuaishouListResponse{}, fmt.Errorf("kuaishou page %d: %w", page, err)
	}
	var response kuaishouListResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return kuaishouListResponse{}, fmt.Errorf("kuaishou page %d decode: %w", page, err)
	}
	if response.Code != 0 {
		return kuaishouListResponse{}, fmt.Errorf("kuaishou page %d code %d: %s", page, response.Code, response.Message)
	}
	return response, nil
}

func kuaishouCanonicalQuery(params url.Values) string {
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		values := append([]string(nil), params[key]...)
		sort.Strings(values)
		encoded := make([]string, 0, len(values))
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			encoded = append(encoded, strings.ReplaceAll(url.QueryEscape(value), "%20", "+"))
		}
		if len(encoded) == 0 {
			continue
		}
		parts = append(parts, key+"="+strings.Join(encoded, ","))
	}
	return strings.Join(parts, "&")
}
