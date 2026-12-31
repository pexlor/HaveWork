package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"recruitpulse/internal/adapter"
	"recruitpulse/internal/domain"
	"recruitpulse/internal/model"
	"recruitpulse/internal/service"
	"recruitpulse/internal/store"
)

var categoryColors = map[string]string{
	"技术":    "#2563eb",
	"产品":    "#8b5cf6",
	"运营":    "#f97316",
	"设计":    "#ec4899",
	"数据":    "#06b6d4",
	"市场与销售": "#ef4444",
	"职能":    "#64748b",
	"内容":    "#84cc16",
	"其他":    "#94a3b8",
}

var familyOrder = func() map[string]int {
	out := make(map[string]int, len(domain.JobFamilies))
	for i, name := range domain.JobFamilies {
		out[name] = i
	}
	return out
}()

// Server exposes the HTTP API for the dashboard.
type Server struct {
	store        *store.Store
	syncService  *service.SyncService
	scheduler    *service.Scheduler
	definitions  []model.CompanyDefinition
	definitionBy map[string]model.CompanyDefinition
	loc          *time.Location
	allowOrigins map[string]bool
	allowAll     bool
	mux          *http.ServeMux
}

func NewServer(
	st *store.Store,
	syncService *service.SyncService,
	scheduler *service.Scheduler,
	adapters []adapter.Adapter,
	loc *time.Location,
	allowedOrigins []string,
) *Server {
	if loc == nil {
		loc = time.Local
	}
	definitions := adapter.Definitions(adapters)
	definitionBy := make(map[string]model.CompanyDefinition, len(definitions))
	for _, definition := range definitions {
		definitionBy[definition.ID] = definition
	}
	allowOrigins := make(map[string]bool)
	allowAll := false
	for _, origin := range allowedOrigins {
		origin = strings.TrimSpace(origin)
		if origin == "*" {
			allowAll = true
			continue
		}
		if origin != "" {
			allowOrigins[strings.TrimRight(origin, "/")] = true
		}
	}
	server := &Server{
		store:        st,
		syncService:  syncService,
		scheduler:    scheduler,
		definitions:  definitions,
		definitionBy: definitionBy,
		loc:          loc,
		allowOrigins: allowOrigins,
		allowAll:     allowAll,
		mux:          http.NewServeMux(),
	}
	server.routes()
	return server
}

func (s *Server) Handler() http.Handler {
	return s.middleware(s.mux)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/dashboard", s.handleDashboard)
	s.mux.HandleFunc("GET /api/companies", s.handleCompanies)
	s.mux.HandleFunc("GET /api/settings/schedule", s.handleGetSchedule)
	s.mux.HandleFunc("PUT /api/settings/schedule", s.handleUpdateSchedule)
	s.mux.HandleFunc("POST /api/sync", s.handleTriggerSync)
	s.mux.HandleFunc("GET /api/sync/status", s.handleSyncStatus)
	s.mux.HandleFunc("GET /api/sync/runs", s.handleSyncRuns)
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := strings.TrimRight(r.Header.Get("Origin"), "/"); origin != "" && (s.allowAll || s.allowOrigins[origin]) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept")
		w.Header().Set("Access-Control-Max-Age", "600")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.Error("http handler panic", "error", recovered, "path", r.URL.Path)
				writeError(w, http.StatusInternalServerError, "服务器内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   model.NormalizeTime(time.Now(), s.loc),
	})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	days, company, category, groupBy, err := s.parseDashboardQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	response, err := s.buildDashboard(time.Now(), days, company, category, groupBy)
	if err != nil {
		slog.Error("build dashboard failed", "error", err)
		writeError(w, http.StatusInternalServerError, "加载看板数据失败")
		return
	}
	writeDashboard(w, r, response)
}

func writeDashboard(w http.ResponseWriter, r *http.Request, response DashboardResponse) {
	raw, err := json.Marshal(response)
	if err != nil {
		slog.Error("encode dashboard failed", "error", err)
		writeError(w, http.StatusInternalServerError, "编码看板数据失败")
		return
	}
	cachePayload := make([]byte, 0, len(raw))
	cachePayload = append(cachePayload, raw...)
	if start := bytes.Index(cachePayload, []byte(`"generatedAt":`)); start >= 0 {
		valueStart := start + len(`"generatedAt":`) + 1
		valueEnd := bytes.IndexByte(cachePayload[valueStart:], '"')
		if valueEnd >= 0 {
			cachePayload = append(cachePayload[:valueStart], cachePayload[valueStart+valueEnd+1:]...)
		}
	}
	etag := `"` + fmt.Sprintf("%x", sha256.Sum256(cachePayload)) + `"`
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(raw); err != nil {
		slog.Error("write dashboard failed", "error", err)
	}
}

func (s *Server) parseDashboardQuery(r *http.Request) (days int, company, category, groupBy string, err error) {
	days = 30
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		days, err = strconv.Atoi(raw)
		if err != nil || days < 7 || days > 365 {
			return 0, "", "", "", errors.New("days 必须在 7 到 365 之间")
		}
	}
	company = strings.TrimSpace(r.URL.Query().Get("company"))
	if company == "" {
		company = "all"
	}
	if company != "all" {
		if _, ok := s.definitionBy[company]; !ok {
			return 0, "", "", "", fmt.Errorf("未知公司: %s", company)
		}
	}
	category = strings.TrimSpace(r.URL.Query().Get("category"))
	if category == "" {
		category = "all"
	}
	if category != "all" {
		if _, ok := familyOrder[category]; !ok {
			return 0, "", "", "", fmt.Errorf("未知岗位类型: %s", category)
		}
	}
	groupBy = strings.TrimSpace(r.URL.Query().Get("groupBy"))
	if groupBy == "" {
		groupBy = "company"
	}
	if groupBy != "company" && groupBy != "category" {
		return 0, "", "", "", errors.New("groupBy 仅支持 company 或 category")
	}
	return days, company, category, groupBy, nil
}

func (s *Server) buildDashboard(now time.Time, days int, company, category, groupBy string) (DashboardResponse, error) {
	latest, previous, err := s.store.LatestTwoPerCompany()
	if err != nil {
		return DashboardResponse{}, err
	}
	runs, err := s.store.ListRuns(10)
	if err != nil {
		return DashboardResponse{}, err
	}
	activeRun, err := s.store.ActiveRun()
	if err != nil {
		return DashboardResponse{}, err
	}
	schedule, err := s.store.GetSchedule()
	if err != nil {
		return DashboardResponse{}, err
	}
	nowInLoc := now.In(s.loc)
	endDate := model.DateIn(nowInLoc, s.loc)
	startDate := model.DateIn(nowInLoc.AddDate(0, 0, -(days-1)), s.loc)
	rangeSnapshots, err := s.store.SnapshotsBetween(startDate, endDate)
	if err != nil {
		return DashboardResponse{}, err
	}

	response := DashboardResponse{
		GeneratedAt: model.NormalizeTime(now, s.loc),
		RangeDays:   days,
		Filters: FilterSelection{
			Company: company, Category: category, GroupBy: groupBy, Days: days,
		},
		FilterOptions: s.buildFilterOptions(latest),
		Schedule:      s.scheduleView(schedule, now),
		ActiveSync:    activeRun,
		RecentRuns:    runs,
	}

	companyStats, err := s.buildCompanyStats(latest, previous, category)
	if err != nil {
		return DashboardResponse{}, err
	}
	categoryStats := s.buildCategoryStats(latest, previous, company, "all")
	response.CompanyStats = companyStats
	response.CategoryStats = categoryStats
	response.Summary = s.buildSummary(company, category, companyStats, categoryStats, latest, previous, runs)
	response.Trend = s.buildTrend(nowInLoc, days, company, category, groupBy, latest, rangeSnapshots)
	response.RecentJobs = s.buildRecentJobs(company, category, latest)
	return response, nil
}

func (s *Server) buildFilterOptions(latest map[string]model.CompanySnapshot) FilterOptions {
	companies := make([]CompanyOption, 0, len(s.definitions))
	totals := make(map[string]int)
	for _, definition := range s.definitions {
		option := CompanyOption{
			ID: definition.ID, Name: definition.Name, ShortName: definition.ShortName,
			Color: definition.Color, Website: definition.Website, Status: "pending",
		}
		if snapshot, ok := latest[definition.ID]; ok {
			option.TotalJobs = snapshot.TotalJobs
			option.Status = "ok"
			for _, item := range snapshot.Categories {
				totals[item.Name] += item.Count
			}
		}
		companies = append(companies, option)
	}
	categories := make([]model.CategoryCount, 0, len(domain.JobFamilies))
	for _, family := range domain.JobFamilies {
		if count := totals[family]; count > 0 {
			categories = append(categories, model.CategoryCount{Name: family, Count: count})
		}
	}
	categories = domain.SortCategoryCounts(categories)
	if len(categories) == 0 {
		for _, family := range domain.JobFamilies {
			categories = append(categories, model.CategoryCount{Name: family, Count: 0})
		}
	}
	return FilterOptions{Companies: companies, Categories: categories}
}

func (s *Server) buildCompanyStats(latest, previous map[string]model.CompanySnapshot, category string) ([]CompanyStat, error) {
	stats := make([]CompanyStat, 0, len(s.definitions))
	total := 0
	for _, definition := range s.definitions {
		stat := CompanyStat{
			ID: definition.ID, Name: definition.Name, ShortName: definition.ShortName,
			Color: definition.Color, Website: definition.Website, Status: "pending",
			Categories: []model.CategoryCount{},
		}
		if snapshot, ok := latest[definition.ID]; ok {
			stat.Status = "ok"
			stat.LastSyncedAt = snapshot.FetchedAt
			stat.TotalJobs = snapshotValue(snapshot, category)
			stat.Categories = domain.SortCategoryCounts(snapshot.Categories)
			stat.RecruitmentTypes = snapshot.RecruitmentTypes
			if top, ok := topCategory(snapshot.Categories); ok {
				stat.TopCategory = top.Name
			}
			if prev, ok := previous[definition.ID]; ok {
				delta := stat.TotalJobs - snapshotValue(prev, category)
				stat.Delta = &delta
			}
		}
		total += stat.TotalJobs
		stats = append(stats, stat)
	}
	for i := range stats {
		if total > 0 {
			stats[i].Share = round1(float64(stats[i].TotalJobs) / float64(total) * 100)
		}
	}
	return stats, nil
}

func (s *Server) buildCategoryStats(latest, previous map[string]model.CompanySnapshot, company, category string) []CategoryStat {
	selectedCompanies := make([]model.CompanyDefinition, 0, len(s.definitions))
	for _, definition := range s.definitions {
		if company == "all" || company == definition.ID {
			selectedCompanies = append(selectedCompanies, definition)
		}
	}
	currentTotals := make(map[string]int)
	previousTotals := make(map[string]int)
	previousAvailable := make(map[string]bool)
	for _, definition := range selectedCompanies {
		if snapshot, ok := latest[definition.ID]; ok {
			for _, item := range snapshot.Categories {
				currentTotals[item.Name] += item.Count
			}
		}
		if prev, ok := previous[definition.ID]; ok {
			previousAvailable[definition.ID] = true
			for _, item := range prev.Categories {
				previousTotals[item.Name] += item.Count
			}
		}
	}

	sum := 0
	for _, count := range currentTotals {
		sum += count
	}
	stats := make([]CategoryStat, 0, len(domain.JobFamilies))
	for _, family := range domain.JobFamilies {
		if category != "all" && family != category {
			continue
		}
		count := currentTotals[family]
		if count == 0 && category == "all" {
			continue
		}
		stat := CategoryStat{Name: family, Count: count, Companies: []CompanyContribution{}}
		if sum > 0 {
			stat.Share = round1(float64(count) / float64(sum) * 100)
		}
		allPrev := len(selectedCompanies) > 0
		prevSum := 0
		for _, definition := range selectedCompanies {
			if !previousAvailable[definition.ID] {
				allPrev = false
				break
			}
			prevSum += categoryCount(previous[definition.ID].Categories, family)
		}
		if allPrev && len(selectedCompanies) > 0 {
			delta := count - prevSum
			stat.Delta = &delta
		}
		for _, definition := range selectedCompanies {
			snapshot, ok := latest[definition.ID]
			if !ok {
				continue
			}
			value := categoryCount(snapshot.Categories, family)
			if value <= 0 {
				continue
			}
			share := 0.0
			if count > 0 {
				share = round1(float64(value) / float64(count) * 100)
			}
			stat.Companies = append(stat.Companies, CompanyContribution{
				ID: definition.ID, Name: definition.Name, ShortName: definition.ShortName,
				Color: definition.Color, Count: value, Share: share,
			})
		}
		sort.SliceStable(stat.Companies, func(i, j int) bool {
			return stat.Companies[i].Count > stat.Companies[j].Count
		})
		stats = append(stats, stat)
	}
	sort.SliceStable(stats, func(i, j int) bool {
		if stats[i].Count != stats[j].Count {
			return stats[i].Count > stats[j].Count
		}
		return familyOrder[stats[i].Name] < familyOrder[stats[j].Name]
	})
	return stats
}

func (s *Server) buildSummary(
	company, category string,
	companyStats []CompanyStat,
	categoryStats []CategoryStat,
	latest, previous map[string]model.CompanySnapshot,
	runs []model.SyncRun,
) Summary {
	summary := Summary{}
	selected := make([]model.CompanyDefinition, 0, len(s.definitions))
	for _, definition := range s.definitions {
		if company == "all" || company == definition.ID {
			selected = append(selected, definition)
		}
	}
	for _, definition := range selected {
		if stat, ok := companyStatByID(companyStats, definition.ID); ok {
			summary.TotalJobs += stat.TotalJobs
			if stat.Status == "ok" {
				summary.CompanyCount++
			}
			if stat.LastSyncedAt > summary.LastSyncedAt {
				summary.LastSyncedAt = stat.LastSyncedAt
			}
		}
	}
	allPrevious := len(selected) > 0
	previousTotal := 0
	for _, definition := range selected {
		if prev, ok := previous[definition.ID]; ok {
			previousTotal += snapshotValue(prev, category)
		} else {
			allPrevious = false
		}
	}
	if allPrevious {
		summary.PreviousTotalJobs = intPtr(previousTotal)
		summary.Delta = intPtr(summary.TotalJobs - previousTotal)
	}
	if category != "all" {
		for _, stat := range categoryStats {
			if stat.Name == category && stat.Count > 0 {
				summary.CategoryCount = 1
				summary.TopCategory = &model.CategoryCount{Name: stat.Name, Count: stat.Count}
			}
		}
	} else {
		for _, stat := range categoryStats {
			if stat.Count > 0 {
				summary.CategoryCount++
			}
		}
		if len(categoryStats) > 0 && categoryStats[0].Count > 0 {
			summary.TopCategory = &model.CategoryCount{Name: categoryStats[0].Name, Count: categoryStats[0].Count}
		}
	}
	if len(runs) > 0 {
		summary.LastRunStatus = runs[0].Status
	} else {
		summary.LastRunStatus = "idle"
	}
	if summary.LastSyncedAt == "" && len(runs) > 0 {
		if runs[0].FinishedAt != nil {
			summary.LastSyncedAt = *runs[0].FinishedAt
		} else {
			summary.LastSyncedAt = runs[0].StartedAt
		}
	}
	return summary
}

func (s *Server) buildTrend(now time.Time, days int, company, category, groupBy string, latest map[string]model.CompanySnapshot, snapshots []model.CompanySnapshot) Trend {
	dates := make([]string, days)
	dateIndex := make(map[string]int, days)
	start := now.AddDate(0, 0, -(days - 1))
	for i := 0; i < days; i++ {
		date := start.AddDate(0, 0, i).Format("2006-01-02")
		dates[i] = date
		dateIndex[date] = i
	}
	byDate := make(map[string]map[string]model.CompanySnapshot)
	for _, snapshot := range snapshots {
		if _, ok := dateIndex[snapshot.SnapshotDate]; !ok {
			continue
		}
		if _, ok := byDate[snapshot.SnapshotDate]; !ok {
			byDate[snapshot.SnapshotDate] = make(map[string]model.CompanySnapshot)
		}
		byDate[snapshot.SnapshotDate][snapshot.CompanyID] = snapshot
	}

	trend := Trend{Dates: dates, Series: []TrendSeries{}, GroupBy: groupBy}
	if groupBy == "company" {
		for _, definition := range s.definitions {
			if company != "all" && definition.ID != company {
				continue
			}
			values := make([]*int, days)
			for date, index := range dateIndex {
				if snapshot, ok := byDate[date][definition.ID]; ok {
					value := snapshotValue(snapshot, category)
					values[index] = intPtr(value)
				}
			}
			trend.Series = append(trend.Series, TrendSeries{
				Key: definition.ID, Name: definition.ShortName, Color: definition.Color, Values: values,
			})
		}
		return trend
	}

	if category != "all" {
		values := categoryTrendValues(s.definitions, company, category, byDate, dateIndex, days)
		trend.Series = append(trend.Series, TrendSeries{
			Key: "category:" + category, Name: category, Color: categoryColor(category), Values: values,
		})
		return trend
	}

	familyTotals := make(map[string]int)
	for _, definition := range s.definitions {
		if company != "all" && definition.ID != company {
			continue
		}
		if snapshot, ok := latest[definition.ID]; ok {
			for _, item := range snapshot.Categories {
				familyTotals[item.Name] += item.Count
			}
		}
	}
	families := make([]string, 0, len(domain.JobFamilies))
	for _, family := range domain.JobFamilies {
		if familyTotals[family] > 0 {
			families = append(families, family)
		}
	}
	if len(families) == 0 {
		families = append(families, domain.JobFamilies...)
	}
	for _, family := range families {
		values := categoryTrendValues(s.definitions, company, family, byDate, dateIndex, days)
		trend.Series = append(trend.Series, TrendSeries{
			Key: "category:" + family, Name: family, Color: categoryColor(family), Values: values,
		})
	}
	return trend
}

func categoryTrendValues(
	definitions []model.CompanyDefinition,
	company, category string,
	byDate map[string]map[string]model.CompanySnapshot,
	dateIndex map[string]int,
	days int,
) []*int {
	values := make([]*int, days)
	for date, index := range dateIndex {
		hasData := false
		sum := 0
		for _, definition := range definitions {
			if company != "all" && definition.ID != company {
				continue
			}
			if snapshot, ok := byDate[date][definition.ID]; ok {
				hasData = true
				sum += categoryCount(snapshot.Categories, category)
			}
		}
		if hasData {
			values[index] = intPtr(sum)
		}
	}
	return values
}

func (s *Server) buildRecentJobs(company, category string, latest map[string]model.CompanySnapshot) []RecentJob {
	out := make([]RecentJob, 0, 12)
	for _, definition := range s.definitions {
		if company != "all" && company != definition.ID {
			continue
		}
		snapshot, ok := latest[definition.ID]
		if !ok {
			continue
		}
		for _, job := range snapshot.SampleJobs {
			if category != "all" && job.Category != category {
				continue
			}
			out = append(out, RecentJob{
				CompanyID: definition.ID, CompanyName: definition.Name, CompanyColor: definition.Color,
				Title: job.Title, Category: job.Category, RawCategory: job.RawCategory,
				Location: job.Location, PublishedAt: job.PublishedAt, URL: job.URL,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].PublishedAt == out[j].PublishedAt {
			return out[i].CompanyName < out[j].CompanyName
		}
		return out[i].PublishedAt > out[j].PublishedAt
	})
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

func (s *Server) scheduleView(schedule model.Schedule, now time.Time) ScheduleView {
	next, _ := service.NextRun(now, schedule, s.loc)
	return ScheduleView{
		Hour: schedule.Hour, Minute: schedule.Minute, Timezone: schedule.Timezone,
		NextRunAt: model.NormalizeTime(next, s.loc),
	}
}

func (s *Server) handleCompanies(w http.ResponseWriter, _ *http.Request) {
	latest, _, err := s.store.LatestTwoPerCompany()
	if err != nil {
		slog.Error("load companies failed", "error", err)
		writeError(w, http.StatusInternalServerError, "加载公司数据失败")
		return
	}
	type companyDetail struct {
		model.CompanyDefinition
		TotalJobs        int                   `json:"totalJobs"`
		Status           string                `json:"status"`
		LastSyncedAt     string                `json:"lastSyncedAt,omitempty"`
		Categories       []model.CategoryCount `json:"categories"`
		RawCategories    []model.CategoryCount `json:"rawCategories"`
		RecruitmentTypes map[string]int        `json:"recruitmentTypes,omitempty"`
		Locations        []model.CategoryCount `json:"locations,omitempty"`
	}
	out := make([]companyDetail, 0, len(s.definitions))
	for _, definition := range s.definitions {
		detail := companyDetail{
			CompanyDefinition: definition, Status: "pending",
			Categories: []model.CategoryCount{}, RawCategories: []model.CategoryCount{},
		}
		if snapshot, ok := latest[definition.ID]; ok {
			detail.TotalJobs = snapshot.TotalJobs
			detail.Status = "ok"
			detail.LastSyncedAt = snapshot.FetchedAt
			detail.Categories = snapshot.Categories
			detail.RawCategories = snapshot.RawCategories
			detail.RecruitmentTypes = snapshot.RecruitmentTypes
			detail.Locations = snapshot.Locations
		}
		out = append(out, detail)
	}
	writeJSON(w, http.StatusOK, map[string]any{"companies": out})
}

func (s *Server) handleGetSchedule(w http.ResponseWriter, _ *http.Request) {
	schedule, err := s.store.GetSchedule()
	if err != nil {
		slog.Error("load schedule failed", "error", err)
		writeError(w, http.StatusInternalServerError, "加载定时设置失败")
		return
	}
	writeJSON(w, http.StatusOK, s.scheduleView(schedule, time.Now()))
}

type scheduleUpdateRequest struct {
	Hour   *int `json:"hour"`
	Minute *int `json:"minute"`
}

func (s *Server) handleUpdateSchedule(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var request scheduleUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if request.Hour == nil || request.Minute == nil {
		writeError(w, http.StatusBadRequest, "hour 和 minute 均为必填项")
		return
	}
	if *request.Hour < 0 || *request.Hour > 23 || *request.Minute < 0 || *request.Minute > 59 {
		writeError(w, http.StatusBadRequest, "同步时间不合法：hour 范围 0-23，minute 范围 0-59")
		return
	}
	schedule := model.Schedule{Hour: *request.Hour, Minute: *request.Minute, Timezone: model.DefaultTimezone}
	if err := s.store.SetSchedule(schedule); err != nil {
		slog.Error("save schedule failed", "error", err)
		writeError(w, http.StatusInternalServerError, "保存定时设置失败")
		return
	}
	s.scheduler.Wake()
	writeJSON(w, http.StatusOK, s.scheduleView(schedule, time.Now()))
}

func (s *Server) handleTriggerSync(w http.ResponseWriter, _ *http.Request) {
	run, accepted, err := s.syncService.Trigger("manual")
	if err != nil {
		slog.Error("trigger sync failed", "error", err)
		writeError(w, http.StatusInternalServerError, "触发同步失败")
		return
	}
	if !accepted {
		writeJSON(w, http.StatusConflict, SyncTriggerResponse{
			Accepted: false, Run: run, Message: "已有同步任务正在进行，请稍候",
		})
		return
	}
	writeJSON(w, http.StatusAccepted, SyncTriggerResponse{Accepted: true, Run: run, Message: "同步任务已启动"})
}

func (s *Server) handleSyncStatus(w http.ResponseWriter, _ *http.Request) {
	active, err := s.store.ActiveRun()
	if err != nil {
		slog.Error("load active sync failed", "error", err)
		writeError(w, http.StatusInternalServerError, "加载同步状态失败")
		return
	}
	latest, err := s.store.LatestRun()
	if err != nil {
		slog.Error("load latest sync failed", "error", err)
		writeError(w, http.StatusInternalServerError, "加载同步状态失败")
		return
	}
	schedule, err := s.store.GetSchedule()
	if err != nil {
		slog.Error("load schedule failed", "error", err)
		writeError(w, http.StatusInternalServerError, "加载同步状态失败")
		return
	}
	writeJSON(w, http.StatusOK, SyncStatusResponse{
		ActiveSync: active, LatestRun: latest, Schedule: s.scheduleView(schedule, time.Now()),
	})
}

func (s *Server) handleSyncRuns(w http.ResponseWriter, r *http.Request) {
	limit := 10
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 100 {
			limit = parsed
		}
	}
	runs, err := s.store.ListRuns(limit)
	if err != nil {
		slog.Error("list sync runs failed", "error", err)
		writeError(w, http.StatusInternalServerError, "加载同步记录失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func snapshotValue(snapshot model.CompanySnapshot, category string) int {
	if category == "all" {
		return snapshot.TotalJobs
	}
	return categoryCount(snapshot.Categories, category)
}

func categoryCount(items []model.CategoryCount, name string) int {
	for _, item := range items {
		if item.Name == name {
			return item.Count
		}
	}
	return 0
}

func topCategory(items []model.CategoryCount) (model.CategoryCount, bool) {
	if len(items) == 0 {
		return model.CategoryCount{}, false
	}
	best := items[0]
	for _, item := range items[1:] {
		if item.Count > best.Count {
			best = item
		}
	}
	return best, best.Count > 0
}

func companyStatByID(items []CompanyStat, id string) (CompanyStat, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return CompanyStat{}, false
}

func categoryColor(name string) string {
	if color, ok := categoryColors[name]; ok {
		return color
	}
	return "#64748b"
}

func intPtr(value int) *int {
	return &value
}

func round1(value float64) float64 {
	return float64(int(value*10+0.5)) / 10
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Error("write json failed", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message})
}
