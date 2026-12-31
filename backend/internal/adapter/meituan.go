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
	meituanEnumURL = "https://zhaopin.meituan.com/api/official/job/search/enum?enumType=JF"
	meituanListURL = "https://zhaopin.meituan.com/api/official/job/getJobList"
)

// MeituanAdapter reads Meituan's public official job list API.
type MeituanAdapter struct {
	http *HTTPClient
}

func NewMeituanAdapter() *MeituanAdapter {
	return &MeituanAdapter{http: NewHTTPClient()}
}

func (a *MeituanAdapter) Definition() model.CompanyDefinition {
	return model.CompanyDefinition{
		ID:        "meituan",
		Name:      "美团",
		ShortName: "美团",
		Color:     "#f2b705",
		Website:   "https://zhaopin.meituan.com/web/position",
	}
}

type meituanCode struct {
	Code    string   `json:"code"`
	SubCode []string `json:"subCode"`
}

type meituanRequest struct {
	Page         meituanPage   `json:"page"`
	JobShareType string        `json:"jobShareType"`
	Keywords     string        `json:"keywords"`
	CityList     []any         `json:"cityList"`
	Department   []any         `json:"department"`
	JfJgList     []meituanCode `json:"jfJgList"`
	JobType      []meituanCode `json:"jobType"`
	TypeCode     []string      `json:"typeCode"`
	SpecialCode  []string      `json:"specialCode"`
}

type meituanPage struct {
	PageNo   int `json:"pageNo"`
	PageSize int `json:"pageSize"`
}

type meituanEnumResponse struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
	Data    []struct {
		Code string `json:"code"`
		Name string `json:"name"`
	} `json:"data"`
}

type meituanJob struct {
	JobUnionID  string `json:"jobUnionId"`
	Name        string `json:"name"`
	JobFamily   string `json:"jobFamily"`
	RefreshTime int64  `json:"refreshTime"`
	CityList    []struct {
		Name string `json:"name"`
	} `json:"cityList"`
}

type meituanListResponse struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
	Data    struct {
		List []meituanJob `json:"list"`
		Page struct {
			TotalCount int `json:"totalCount"`
		} `json:"page"`
	} `json:"data"`
}

func (a *MeituanAdapter) Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error) {
	enumBody, err := a.http.Do(ctx, "GET", meituanEnumURL, nil, "", a.headers())
	if err != nil {
		return model.AdapterResult{}, fmt.Errorf("meituan categories: %w", err)
	}
	var enumResponse meituanEnumResponse
	if err := json.Unmarshal(enumBody, &enumResponse); err != nil {
		return model.AdapterResult{}, fmt.Errorf("meituan categories decode: %w", err)
	}
	if enumResponse.Status != 1 {
		return model.AdapterResult{}, fmt.Errorf("meituan categories failed: %s", enumResponse.Message)
	}

	first, err := a.fetchList(ctx, 20, nil, nil)
	if err != nil {
		return model.AdapterResult{}, err
	}
	total := first.Data.Page.TotalCount

	categoryCounts := make([]model.CategoryCount, len(enumResponse.Data))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(2)
	for i, category := range enumResponse.Data {
		i, category := i, category
		group.Go(func() error {
			response, fetchErr := a.fetchList(groupCtx, 1, []meituanCode{{Code: category.Code, SubCode: []string{}}}, nil)
			if fetchErr != nil {
				return fmt.Errorf("meituan category %s: %w", category.Name, fetchErr)
			}
			categoryCounts[i] = model.CategoryCount{Name: category.Name, Count: response.Data.Page.TotalCount}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	var socialCount, campusCount, internCount int
	group, groupCtx = errgroup.WithContext(ctx)
	group.Go(func() error {
		response, fetchErr := a.fetchList(groupCtx, 1, nil, []meituanCode{{Code: "3", SubCode: []string{}}})
		if fetchErr != nil {
			return fmt.Errorf("meituan social count: %w", fetchErr)
		}
		socialCount = response.Data.Page.TotalCount
		return nil
	})
	group.Go(func() error {
		response, fetchErr := a.fetchList(groupCtx, 1, nil, []meituanCode{{Code: "1", SubCode: []string{}}})
		if fetchErr != nil {
			return fmt.Errorf("meituan campus count: %w", fetchErr)
		}
		campusCount = response.Data.Page.TotalCount
		return nil
	})
	group.Go(func() error {
		response, fetchErr := a.fetchList(groupCtx, 1, nil, []meituanCode{{Code: "2", SubCode: []string{}}})
		if fetchErr != nil {
			return fmt.Errorf("meituan intern count: %w", fetchErr)
		}
		internCount = response.Data.Page.TotalCount
		return nil
	})
	if err := group.Wait(); err != nil {
		return model.AdapterResult{}, err
	}

	sum := 0
	rawCategories := make([]model.CategoryCount, 0, len(categoryCounts)+1)
	for _, item := range categoryCounts {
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
	if len(first.Data.List) < limit {
		limit = len(first.Data.List)
	}
	sampleJobs := make([]model.SampleJob, 0, limit)
	for _, job := range first.Data.List[:limit] {
		rawCategory := strings.TrimSpace(job.JobFamily)
		if rawCategory == "" {
			rawCategory = "其他"
		}
		locations := make([]string, 0, 2)
		for i, city := range job.CityList {
			if i >= 2 {
				break
			}
			if name := strings.TrimSpace(city.Name); name != "" {
				locations = append(locations, name)
			}
		}
		published := ""
		if job.RefreshTime > 0 {
			published = time.UnixMilli(job.RefreshTime).In(now.Location()).Format("2006-01-02")
		}
		sampleJobs = append(sampleJobs, model.SampleJob{
			Title:       strings.TrimSpace(job.Name),
			Category:    domain.NormalizeCategory(rawCategory),
			RawCategory: rawCategory,
			Location:    strings.Join(locations, " / "),
			PublishedAt: published,
			URL:         "https://zhaopin.meituan.com/web/position/detail?jobUnionId=" + url.QueryEscape(job.JobUnionID),
		})
	}

	recruitmentTypes := recruitmentTypesOrNil(map[string]int{
		"社招": socialCount,
		"校招": campusCount,
		"实习": internCount,
	})

	return model.AdapterResult{
		TotalJobs:        total,
		RawCategories:    rawCategories,
		RecruitmentTypes: recruitmentTypes,
		SampleJobs:       sampleJobs,
	}, nil
}

func (a *MeituanAdapter) headers() map[string]string {
	return map[string]string{
		"Referer": "https://zhaopin.meituan.com/web/position",
		"Origin":  "https://zhaopin.meituan.com",
	}
}

func (a *MeituanAdapter) fetchList(ctx context.Context, pageSize int, jfJgList, jobType []meituanCode) (meituanListResponse, error) {
	if jfJgList == nil {
		jfJgList = []meituanCode{}
	}
	if jobType == nil {
		jobType = []meituanCode{}
	}
	payload := meituanRequest{
		Page:         meituanPage{PageNo: 1, PageSize: pageSize},
		JobShareType: "1",
		Keywords:     "",
		CityList:     []any{},
		Department:   []any{},
		JfJgList:     jfJgList,
		JobType:      jobType,
		TypeCode:     []string{},
		SpecialCode:  []string{},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return meituanListResponse{}, err
	}
	responseBody, err := a.http.Do(ctx, "POST", meituanListURL, body, "application/json", a.headers())
	if err != nil {
		return meituanListResponse{}, fmt.Errorf("meituan job list: %w", err)
	}
	var response meituanListResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return meituanListResponse{}, fmt.Errorf("meituan job list decode: %w", err)
	}
	if response.Status != 1 {
		return meituanListResponse{}, fmt.Errorf("meituan job list failed: %s", response.Message)
	}
	return response, nil
}
