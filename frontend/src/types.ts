export interface CategoryCount {
  name: string;
  count: number;
}

export interface ScheduleView {
  hour: number;
  minute: number;
  timezone: string;
  nextRunAt: string;
}

export interface FilterSelection {
  company: string;
  category: string;
  groupBy: 'company' | 'category';
  days: number;
}

export interface CompanyOption {
  id: string;
  name: string;
  shortName: string;
  color: string;
  website: string;
  totalJobs: number;
  status: string;
}

export interface FilterOptions {
  companies: CompanyOption[];
  categories: CategoryCount[];
}

export interface CompanyStat {
  id: string;
  name: string;
  shortName: string;
  color: string;
  website: string;
  totalJobs: number;
  share: number;
  delta: number | null;
  status: string;
  lastSyncedAt: string;
  topCategory: string;
  categories: CategoryCount[];
  recruitmentTypes?: Record<string, number>;
}

export interface CompanyContribution {
  id: string;
  name: string;
  shortName: string;
  color: string;
  count: number;
  share: number;
}

export interface CategoryStat {
  name: string;
  count: number;
  share: number;
  delta: number | null;
  companies: CompanyContribution[];
}

export interface Summary {
  totalJobs: number;
  previousTotalJobs: number | null;
  delta: number | null;
  companyCount: number;
  categoryCount: number;
  topCategory: CategoryCount | null;
  lastSyncedAt: string;
  lastRunStatus: string;
}

export interface TrendSeries {
  key: string;
  name: string;
  color: string;
  values: Array<number | null>;
}

export interface Trend {
  dates: string[];
  series: TrendSeries[];
  groupBy: 'company' | 'category';
}

export interface RecentJob {
  companyId: string;
  companyName: string;
  companyColor: string;
  title: string;
  category: string;
  rawCategory?: string;
  location?: string;
  publishedAt?: string;
  url?: string;
}

export interface RunDetail {
  companyId: string;
  companyName: string;
  ok: boolean;
  totalJobs: number;
  durationMs: number;
  error?: string;
}

export interface SyncRun {
  id: number;
  trigger: string;
  status: 'running' | 'success' | 'partial' | 'failed';
  startedAt: string;
  finishedAt?: string;
  durationMs: number;
  totalJobs: number;
  companiesOk: number;
  companiesCompleted: number;
  companiesTotal: number;
  errorMessage?: string;
  details: RunDetail[];
}

export interface DashboardResponse {
  generatedAt: string;
  rangeDays: number;
  filters: FilterSelection;
  filterOptions: FilterOptions;
  summary: Summary;
  companyStats: CompanyStat[];
  categoryStats: CategoryStat[];
  trend: Trend;
  recentJobs: RecentJob[];
  recentRuns: SyncRun[];
  schedule: ScheduleView;
  activeSync: SyncRun | null;
}

export interface SyncStatusResponse {
  activeSync: SyncRun | null;
  latestRun: SyncRun | null;
  schedule: ScheduleView;
}

export interface SyncTriggerResponse {
  accepted: boolean;
  run: SyncRun;
  message?: string;
}
