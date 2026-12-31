import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowDownRight,
  ArrowUpRight,
  Briefcase,
  Building2,
  CalendarClock,
  Check,
  CheckCircle2,
  Clock3,
  ExternalLink,
  Layers,
  Minus,
  RefreshCw,
  Save,
  Sparkles,
  X,
  XCircle,
  Zap,
} from 'lucide-react';
import { getDashboard, getSyncStatus, triggerSync, updateSchedule } from './api';
import CategoryDonut from './components/CategoryDonut';
import TrendChart from './components/TrendChart';
import { categoryColor } from './lib/colors';
import {
  formatClock,
  formatCompact,
  formatDateTime,
  formatDuration,
  formatFullDateTime,
  formatNumber,
  runStatusLabel,
  triggerLabel,
} from './lib/format';
import type { CompanyStat, DashboardResponse, SyncRun } from './types';

type GroupBy = 'company' | 'category';

interface ToastState {
  tone: 'success' | 'info' | 'error';
  message: string;
}

const RANGE_OPTIONS = [7, 30, 90] as const;
const HOURS = Array.from({ length: 24 }, (_, index) => index);
const MINUTES = Array.from({ length: 60 }, (_, index) => index);
const RECRUITMENT_TYPE_ORDER = ['社招', '校招', '实习'];
const RECRUITMENT_TYPE_COLORS: Record<string, string> = {
  社招: '#2563eb',
  校招: '#7c3aed',
  实习: '#059669',
};

interface RecruitmentTypeEntry {
  name: string;
  count: number;
  color: string;
}

function deltaMeta(delta: number | null): { text: string; tone: 'up' | 'down' | 'flat' } | null {
  if (delta === null) return null;
  if (delta > 0) return { text: `+${formatNumber(delta)}`, tone: 'up' };
  if (delta < 0) return { text: `-${formatNumber(Math.abs(delta))}`, tone: 'down' };
  return { text: '持平', tone: 'flat' };
}

function statusTone(status: string): string {
  switch (status) {
    case 'success':
      return 'ok';
    case 'partial':
      return 'warn';
    case 'failed':
      return 'danger';
    case 'running':
      return 'active';
    default:
      return 'muted';
  }
}

function recruitmentTypeEntries(types?: Record<string, number>): RecruitmentTypeEntry[] {
  if (!types) return [];
  const order = (name: string) => {
    const index = RECRUITMENT_TYPE_ORDER.indexOf(name);
    return index === -1 ? RECRUITMENT_TYPE_ORDER.length : index;
  };
  return Object.entries(types)
    .filter(([, count]) => count > 0)
    .sort(([nameA, countA], [nameB, countB]) => order(nameA) - order(nameB) || countB - countA)
    .map(([name, count]) => ({
      name,
      count,
      color: RECRUITMENT_TYPE_COLORS[name] || '#64748b',
    }));
}

function aggregateRecruitmentTypes(items: CompanyStat[]): RecruitmentTypeEntry[] {
  const totals: Record<string, number> = {};
  for (const item of items) {
    if (!item.recruitmentTypes) continue;
    for (const [name, count] of Object.entries(item.recruitmentTypes)) {
      if (count > 0) totals[name] = (totals[name] || 0) + count;
    }
  }
  return recruitmentTypeEntries(totals);
}

export default function App() {
  const [days, setDays] = useState(30);
  const [company, setCompany] = useState('all');
  const [category, setCategory] = useState('all');
  const [groupBy, setGroupBy] = useState<GroupBy>('company');
  const [data, setData] = useState<DashboardResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [refreshTick, setRefreshTick] = useState(0);

  const [activeSync, setActiveSync] = useState<SyncRun | null>(null);
  const [triggering, setTriggering] = useState(false);

  const [scheduleHour, setScheduleHour] = useState(9);
  const [scheduleMinute, setScheduleMinute] = useState(0);
  const [scheduleDirty, setScheduleDirty] = useState(false);
  const [savingSchedule, setSavingSchedule] = useState(false);

  const [toast, setToast] = useState<ToastState | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    getDashboard({ days, company, category, groupBy }, controller.signal)
      .then((response) => {
        setData(response);
        setError(null);
        if (response.activeSync) setActiveSync(response.activeSync);
      })
      .catch((requestError: unknown) => {
        if (requestError instanceof DOMException && requestError.name === 'AbortError') return;
        setError(requestError instanceof Error ? requestError.message : '加载数据失败');
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [days, company, category, groupBy, refreshTick]);

  useEffect(() => {
    if (!data || scheduleDirty) return;
    setScheduleHour(data.schedule.hour);
    setScheduleMinute(data.schedule.minute);
  }, [data, scheduleDirty]);

  useEffect(() => {
    if (!toast) return;
    const timer = window.setTimeout(() => setToast(null), 4200);
    return () => window.clearTimeout(timer);
  }, [toast]);

  const activeRunId = activeSync?.id ?? data?.activeSync?.id ?? null;

  useEffect(() => {
    if (!activeRunId) return;
    let cancelled = false;
    const poll = async () => {
      try {
        const [status, dashboard] = await Promise.all([
          getSyncStatus(),
          getDashboard({ days, company, category, groupBy }),
        ]);
        if (cancelled) return;
        if (dashboard) {
          setData(dashboard);
          setError(null);
        }
        if (status.activeSync) {
          setActiveSync(status.activeSync);
          return;
        }
        setActiveSync(null);
        setRefreshTick((tick) => tick + 1);
        if (status.latestRun) {
          if (status.latestRun.status === 'failed') {
            setToast({ tone: 'error', message: '同步完成，但全部公司采集失败，请查看同步记录' });
          } else if (status.latestRun.status === 'partial') {
            setToast({ tone: 'info', message: '同步完成，部分公司采集失败，可查看下方详情' });
          } else {
            setToast({
              tone: 'success',
              message: `同步完成，共采集 ${formatNumber(status.latestRun.totalJobs)} 个职位`,
            });
          }
        }
      } catch {
        // 轮询失败时保持下一轮重试
      }
    };
    const timer = window.setInterval(poll, 2500);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [activeRunId, days, company, category, groupBy]);

  const handleSync = useCallback(async () => {
    if (triggering) return;
    setTriggering(true);
    try {
      const response = await triggerSync();
      if (response.accepted) {
        setActiveSync(response.run);
        setToast({ tone: 'success', message: '同步任务已启动，正在采集各公司官网' });
      } else {
        setActiveSync(response.run);
        setToast({ tone: 'info', message: response.message || '已有同步任务正在进行' });
      }
    } catch (requestError: unknown) {
      setToast({
        tone: 'error',
        message: requestError instanceof Error ? requestError.message : '触发同步失败',
      });
    } finally {
      setTriggering(false);
    }
  }, [triggering]);

  const handleSaveSchedule = useCallback(async () => {
    if (savingSchedule) return;
    setSavingSchedule(true);
    try {
      const schedule = await updateSchedule(scheduleHour, scheduleMinute);
      setData((previous) => (previous ? { ...previous, schedule } : previous));
      setScheduleDirty(false);
      setToast({
        tone: 'success',
        message: `已设置为每天 ${formatClock(schedule.hour, schedule.minute)} 自动同步`,
      });
    } catch (requestError: unknown) {
      setToast({
        tone: 'error',
        message: requestError instanceof Error ? requestError.message : '保存定时设置失败',
      });
    } finally {
      setSavingSchedule(false);
    }
  }, [scheduleHour, scheduleMinute, savingSchedule]);

  const handleCompanySelect = useCallback((id: string) => {
    setCompany((current) => (current === id ? 'all' : id));
  }, []);

  const handleCategorySelect = useCallback((name: string) => {
    setCategory((current) => (current === name ? 'all' : name));
  }, []);

  const isSyncing = Boolean(activeRunId) || triggering;
  const allCompanyTotal = useMemo(
    () => (data ? data.companyStats.reduce((sum, item) => sum + item.totalJobs, 0) : 0),
    [data],
  );
  const selectedCompany = useMemo(
    () => (data && company !== 'all' ? data.companyStats.find((item) => item.id === company) : null),
    [data, company],
  );
  const allRecruitmentTypeStats = useMemo(
    () => (data ? aggregateRecruitmentTypes(data.companyStats) : []),
    [data],
  );
  const recruitmentTypeStats = useMemo(() => {
    if (!data) return [];
    if (company === 'all') return allRecruitmentTypeStats;
    return aggregateRecruitmentTypes(data.companyStats.filter((item) => item.id === company));
  }, [allRecruitmentTypeStats, company, data]);
  const recruitmentTypeTotal = recruitmentTypeStats.reduce((sum, item) => sum + item.count, 0);
  const selectedCompanyName = selectedCompany?.name ?? data?.filterOptions.companies.find((item) => item.id === company)?.name;

  if (!data && loading) {
    return (
      <div className="app">
        <div className="ambient" aria-hidden="true" />
        <header className="topbar">
          <div className="brand">
            <div className="brand-mark">
              <Activity size={20} strokeWidth={2.4} />
            </div>
            <div>
              <div className="brand-name">招聘脉搏</div>
              <div className="brand-sub">互联网大厂官网招聘监测</div>
            </div>
          </div>
        </header>
        <SkeletonDashboard />
      </div>
    );
  }

  if (!data) {
    return (
      <div className="app">
        <div className="ambient" aria-hidden="true" />
        <header className="topbar">
          <div className="brand">
            <div className="brand-mark">
              <Activity size={20} strokeWidth={2.4} />
            </div>
            <div>
              <div className="brand-name">招聘脉搏</div>
              <div className="brand-sub">互联网大厂官网招聘监测</div>
            </div>
          </div>
        </header>
        <div className="state-card">
          <AlertTriangle size={28} />
          <h2>看板数据加载失败</h2>
          <p>{error || '请确认后端服务已启动后重试'}</p>
          <button type="button" className="btn primary" onClick={() => setRefreshTick((tick) => tick + 1)}>
            <RefreshCw size={15} />
            重新加载
          </button>
        </div>
      </div>
    );
  }

  const { summary, schedule, recentRuns, categoryStats, companyStats } = data;
  const summaryDelta = deltaMeta(summary.delta);
  const hasSynced = Boolean(summary.lastSyncedAt);
  const latestRun = recentRuns[0];
  const scheduleChanged = scheduleHour !== schedule.hour || scheduleMinute !== schedule.minute;
  const scheduleNext = scheduleChanged
    ? '保存后生效'
    : formatFullDateTime(schedule.nextRunAt);

  return (
    <div className="app">
      <div className="ambient" aria-hidden="true" />
      <header className="topbar">
        <div className="brand">
          <div className="brand-mark">
            <Activity size={20} strokeWidth={2.4} />
          </div>
          <div>
            <div className="brand-name">招聘脉搏</div>
            <div className="brand-sub">互联网大厂官网招聘监测</div>
          </div>
        </div>
        <div className="topbar-actions">
          <div className="next-run-pill" title="每日自动同步时间">
            <CalendarClock size={14} />
            <span>每日 {formatClock(schedule.hour, schedule.minute)} · 下次 {formatDateTime(schedule.nextRunAt)}</span>
          </div>
          <button type="button" className="btn primary" onClick={handleSync} disabled={isSyncing}>
            <RefreshCw size={15} className={isSyncing ? 'spin' : ''} />
            {isSyncing ? '同步中…' : '立即同步'}
          </button>
        </div>
      </header>

      {error && (
        <div className="banner warn">
          <AlertTriangle size={15} />
          <span>刷新失败：{error}，当前展示的是上次加载的数据</span>
          <button type="button" onClick={() => setRefreshTick((tick) => tick + 1)}>
            重试
          </button>
        </div>
      )}

      {activeRunId && (
        <div className="banner active-sync">
          <span className="pulse-dot" />
          <div className="active-sync-content">
            <div className="active-sync-text">
              <span>正在采集 {data.filterOptions.companies.length} 家官网招聘数据…</span>
              <span className="sync-progress-meta">
                已完成 {activeSync?.companiesCompleted ?? 0}/{activeSync?.companiesTotal ?? data.filterOptions.companies.length} ·{' '}
                {activeSync?.companiesOk ?? 0} 成功 ·{' '}
                {(activeSync?.companiesCompleted ?? activeSync?.details.length ?? 0) - (activeSync?.companiesOk ?? 0)} 失败
              </span>
            </div>
            <div className="sync-progress" aria-hidden="true">
              <span
                style={{
                  width: `${Math.min(
                    100,
                    ((activeSync?.companiesCompleted ?? activeSync?.details.length ?? 0) /
                      Math.max(activeSync?.companiesTotal ?? data.filterOptions.companies.length, 1)) *
                      100,
                  )}%`,
                }}
              />
            </div>
          </div>
        </div>
      )}

      {!hasSynced && !activeRunId && (
        <div className="banner warn">
          <Sparkles size={15} />
          <span>还没有采集到数据，点击「立即同步」完成首次采集。历史趋势需每日积累后逐步呈现。</span>
        </div>
      )}

      <section className="kpi-grid" aria-label="核心指标">
        <article className="kpi-card">
          <div className="kpi-head">
            <span className="kpi-icon accent">
              <Briefcase size={16} />
            </span>
            <span className="kpi-label">在招职位</span>
            {summaryDelta ? (
              <span className={`delta-pill ${summaryDelta.tone}`}>
                {summaryDelta.tone === 'up' && <ArrowUpRight size={12} />}
                {summaryDelta.tone === 'down' && <ArrowDownRight size={12} />}
                {summaryDelta.text}
              </span>
            ) : (
              <span className="delta-pill flat">数据积累中</span>
            )}
          </div>
          <div className="kpi-value">{formatNumber(summary.totalJobs)}</div>
          <div className="kpi-sub">
            {company === 'all'
              ? `覆盖 ${data.filterOptions.companies.length} 家官网公开岗位`
              : `${selectedCompanyName ?? ''} 官网公开岗位`}
            {category !== 'all' ? ` · 仅${category}` : ''}
          </div>
        </article>

        <article className="kpi-card">
          <div className="kpi-head">
            <span className="kpi-icon blue">
              <Building2 size={16} />
            </span>
            <span className="kpi-label">覆盖公司</span>
          </div>
          <div className="kpi-value">
            {summary.companyCount}
            <small> / {data.filterOptions.companies.length}</small>
          </div>
          <div className="kpi-sub">
            {company === 'all' ? '全部官网接口采集正常' : `已聚焦 ${selectedCompanyName ?? '当前公司'}`}
          </div>
        </article>

        <article className="kpi-card">
          <div className="kpi-head">
            <span className="kpi-icon violet">
              <Layers size={16} />
            </span>
            <span className="kpi-label">{category === 'all' ? '岗位大类' : '当前岗位筛选'}</span>
          </div>
          <div className="kpi-value">
            {summary.topCategory ? summary.topCategory.name : '—'}
            {summary.topCategory && <small> · {formatCompact(summary.topCategory.count)}</small>}
          </div>
          <div className="kpi-sub">
            {category === 'all'
              ? summary.topCategory
                ? `需求最旺盛的岗位类型，共 ${summary.categoryCount} 个分类`
                : '暂无分类数据'
              : `共 ${formatNumber(summary.totalJobs)} 个匹配职位`}
          </div>
        </article>

        <article className="kpi-card">
          <div className="kpi-head">
            <span className="kpi-icon green">
              <Clock3 size={16} />
            </span>
            <span className="kpi-label">最近同步</span>
            <span className={`status-badge ${statusTone(summary.lastRunStatus)}`}>
              {summary.lastRunStatus === 'idle' ? '未同步' : runStatusLabel(summary.lastRunStatus)}
            </span>
          </div>
          <div className="kpi-value compact">{hasSynced ? formatDateTime(summary.lastSyncedAt) : '—'}</div>
          <div className="kpi-sub">
            下次自动同步 {formatDateTime(schedule.nextRunAt)}
          </div>
        </article>
      </section>

      <section className="filter-bar" aria-label="筛选条件">
        <div className="filter-block">
          <span className="filter-label">时间范围</span>
          <div className="segmented">
            {RANGE_OPTIONS.map((option) => (
              <button
                type="button"
                key={option}
                className={days === option ? 'active' : ''}
                onClick={() => setDays(option)}
              >
                {option} 天
              </button>
            ))}
          </div>
        </div>
        <div className="filter-block">
          <span className="filter-label">公司筛选</span>
          <button
            type="button"
            className={`filter-chip ${company === 'all' ? 'active' : ''}`}
            onClick={() => setCompany('all')}
          >
            全部公司
          </button>
          {data.filterOptions.companies.map((item) => (
            <button
              type="button"
              key={item.id}
              className={`filter-chip ${company === item.id ? 'active' : ''}`}
              onClick={() => handleCompanySelect(item.id)}
            >
              <i style={{ background: item.color }} />
              {item.shortName}
            </button>
          ))}
        </div>
        {category !== 'all' && (
          <div className="filter-block">
            <span className="filter-label">岗位类型</span>
            <button type="button" className="filter-chip active" onClick={() => setCategory('all')}>
              <i style={{ background: categoryColor(category) }} />
              {category}
              <X size={12} />
            </button>
          </div>
        )}
        {(company !== 'all' || category !== 'all') && (
          <button
            type="button"
            className="clear-filters"
            onClick={() => {
              setCompany('all');
              setCategory('all');
            }}
          >
            清除全部筛选
          </button>
        )}
      </section>

      {category === 'all' && recruitmentTypeStats.length > 0 && (
        <section className="panel recruitment-panel" aria-label="招聘类型构成">
          <div className="panel-head">
            <div>
              <h2>招聘类型构成</h2>
              <p>
                {company === 'all' ? '全部公司' : selectedCompanyName} · 按官网公开接口口径区分社招 / 校招 / 实习
              </p>
            </div>
            <span className="panel-meta">已识别 {formatNumber(recruitmentTypeTotal)} 个职位</span>
          </div>
          <div className="recruitment-summary">
            {recruitmentTypeStats.map((item) => {
              const share = recruitmentTypeTotal > 0 ? (item.count / recruitmentTypeTotal) * 100 : 0;
              return (
                <div className="recruitment-summary-item" key={item.name}>
                  <div className="recruitment-summary-head">
                    <span className="recruitment-type-name">
                      <i style={{ background: item.color }} />
                      {item.name}
                    </span>
                    <span className="recruitment-summary-count">{formatNumber(item.count)}</span>
                  </div>
                  <div className="recruitment-summary-track">
                    <span style={{ width: `${Math.max(share, 1.5)}%`, background: item.color }} />
                  </div>
                  <span className="recruitment-summary-share">{share.toFixed(1)}%</span>
                </div>
              );
            })}
          </div>
        </section>
      )}

      <div className="main-grid">
        <section className="panel trend-panel">
          <div className="panel-head">
            <div>
              <h2>招聘趋势</h2>
              <p>每日快照 · 缺失日期保持断线，不补零</p>
            </div>
            <div className="segmented subtle">
              <button
                type="button"
                className={groupBy === 'company' ? 'active' : ''}
                onClick={() => setGroupBy('company')}
              >
                按公司
              </button>
              <button
                type="button"
                className={groupBy === 'category' ? 'active' : ''}
                onClick={() => setGroupBy('category')}
              >
                按岗位
              </button>
            </div>
          </div>
          <TrendChart trend={data.trend} />
        </section>

        <section className="panel donut-panel">
          <div className="panel-head">
            <div>
              <h2>岗位类型分布</h2>
              <p>{company === 'all' ? '全部公司' : selectedCompanyName} · 点击可筛选</p>
            </div>
            {category !== 'all' && (
              <button type="button" className="link-btn" onClick={() => setCategory('all')}>
                查看全部
              </button>
            )}
          </div>
          <CategoryDonut
            categories={categoryStats}
            selectedCategory={category}
            onSelect={handleCategorySelect}
          />
        </section>
      </div>

      <section className="panel companies-panel">
        <div className="panel-head">
          <div>
            <h2>公司招聘概览</h2>
            <p>点击卡片筛选单家公司，再次点击取消</p>
          </div>
          <span className="panel-meta">{companyStats.length} 家官网</span>
        </div>
        <div className="company-grid">
          <button
            type="button"
            className={`company-card all-card ${company === 'all' ? 'selected' : ''}`}
            onClick={() => setCompany('all')}
          >
            <div className="company-top">
              <span className="company-avatar all">
                <Building2 size={17} />
              </span>
              <div className="company-title">
                <strong>全部公司</strong>
                <span>{companyStats.length} 家官网合计</span>
              </div>
              {company === 'all' && (
                <span className="selected-mark">
                  <Check size={13} strokeWidth={3} />
                </span>
              )}
            </div>
            <div className="company-total">
              {formatNumber(allCompanyTotal)}
              {category !== 'all' && <small> · {category}</small>}
            </div>
            {category === 'all' && allRecruitmentTypeStats.length > 0 && (
              <div className="company-types">
                {allRecruitmentTypeStats.map((type) => (
                  <span
                    key={type.name}
                    className="company-type-pill"
                    style={{ color: type.color, background: `${type.color}12` }}
                    title={`${type.name} ${formatNumber(type.count)} 个职位`}
                  >
                    {type.name}
                    <strong>{formatCompact(type.count)}</strong>
                  </span>
                ))}
              </div>
            )}
            <div className="all-card-foot">
              <span>平均单家 {formatNumber(Math.round(allCompanyTotal / Math.max(companyStats.length, 1)))}</span>
              <span>{category === 'all' ? '全岗位' : category}</span>
            </div>
          </button>

          {companyStats.map((item) => {
            const meta = deltaMeta(item.delta);
            const selected = company === item.id;
            const typeEntries = recruitmentTypeEntries(item.recruitmentTypes);
            return (
              <article
                key={item.id}
                className={`company-card ${selected ? 'selected' : ''}`}
                onClick={() => handleCompanySelect(item.id)}
                role="button"
                tabIndex={0}
                onKeyDown={(event) => {
                  if (event.key === 'Enter' || event.key === ' ') {
                    event.preventDefault();
                    handleCompanySelect(item.id);
                  }
                }}
                aria-pressed={selected}
              >
                <div className="company-top">
                  <span className="company-avatar" style={{ background: item.color }}>
                    {item.shortName.slice(0, 1)}
                  </span>
                  <div className="company-title">
                    <strong>{item.name}</strong>
                    <span>{item.status === 'ok' ? `同步于 ${formatDateTime(item.lastSyncedAt)}` : '待采集'}</span>
                  </div>
                  <a
                    className="icon-link"
                    href={item.website}
                    target="_blank"
                    rel="noreferrer"
                    title={`打开${item.name}招聘官网`}
                    onClick={(event) => event.stopPropagation()}
                  >
                    <ExternalLink size={14} />
                  </a>
                </div>
                <div className="company-total-row">
                  <span className="company-total">{formatNumber(item.totalJobs)}</span>
                  <span className="company-share">{item.share.toFixed(1)}%</span>
                  {meta && (
                    <span className={`delta-pill mini ${meta.tone}`}>
                      {meta.tone === 'up' && <ArrowUpRight size={11} />}
                      {meta.tone === 'down' && <ArrowDownRight size={11} />}
                      {meta.tone === 'flat' && <Minus size={11} />}
                      {meta.text}
                    </span>
                  )}
                </div>
                <div className="share-track">
                  <span style={{ width: `${Math.max(item.share, 1.5)}%`, background: item.color }} />
                </div>
                {category === 'all' && typeEntries.length > 0 && (
                  <div className="company-types">
                    {typeEntries.map((type) => (
                      <span
                        key={type.name}
                        className="company-type-pill"
                        style={{ color: type.color, background: `${type.color}12` }}
                        title={`${type.name} ${formatNumber(type.count)} 个职位`}
                      >
                        {type.name}
                        <strong>{formatCompact(type.count)}</strong>
                      </span>
                    ))}
                  </div>
                )}
                <div className="company-foot">
                  <span className="company-top-category">
                    <i style={{ background: categoryColor(item.topCategory) }} />
                    {item.topCategory ? `主力 ${item.topCategory}` : '暂无分类'}
                  </span>
                  {selected && <span className="selected-hint">已筛选</span>}
                </div>
              </article>
            );
          })}
        </div>
      </section>

      <div className="bottom-grid">
        <section className="panel sync-panel">
          <div className="panel-head">
            <div>
              <h2>同步中心</h2>
              <p>每日定时采集，也可随时手动触发</p>
            </div>
            <Zap size={17} className="sync-icon" />
          </div>

          <div className="schedule-editor">
            <div className="schedule-hero">
              <div className="schedule-clock">{formatClock(scheduleHour, scheduleMinute)}</div>
              <div className="schedule-hero-meta">
                <strong>每天自动同步</strong>
                <span>时区 Asia/Shanghai</span>
              </div>
            </div>
            <div className="schedule-form">
              <label>
                <span>小时</span>
                <select
                  value={scheduleHour}
                  onChange={(event) => {
                    setScheduleHour(Number(event.target.value));
                    setScheduleDirty(true);
                  }}
                >
                  {HOURS.map((hour) => (
                    <option key={hour} value={hour}>
                      {String(hour).padStart(2, '0')} 点
                    </option>
                  ))}
                </select>
              </label>
              <label>
                <span>分钟</span>
                <select
                  value={scheduleMinute}
                  onChange={(event) => {
                    setScheduleMinute(Number(event.target.value));
                    setScheduleDirty(true);
                  }}
                >
                  {MINUTES.map((minute) => (
                    <option key={minute} value={minute}>
                      {String(minute).padStart(2, '0')} 分
                    </option>
                  ))}
                </select>
              </label>
              <button
                type="button"
                className="btn dark"
                onClick={handleSaveSchedule}
                disabled={savingSchedule || !scheduleChanged}
              >
                <Save size={14} />
                {savingSchedule ? '保存中…' : '保存定时'}
              </button>
            </div>
            <div className="schedule-next">
              <CalendarClock size={14} />
              <span>下次自动同步：{scheduleNext}</span>
            </div>
          </div>

          {latestRun && (
            <div className="latest-run">
              <div className="latest-run-head">
                <span className="run-title">最近一次同步</span>
                <span className={`status-badge ${statusTone(latestRun.status)}`}>
                  {runStatusLabel(latestRun.status)}
                </span>
              </div>
              <div className="latest-run-summary">
                <span>{triggerLabel(latestRun.trigger)}</span>
                <span>{formatDateTime(latestRun.finishedAt || latestRun.startedAt)}</span>
                <span>{formatDuration(latestRun.durationMs)}</span>
                <span>{formatNumber(latestRun.totalJobs)} 职位</span>
              </div>
              {latestRun.details && latestRun.details.length > 0 && (
                <div className="run-details">
                  {latestRun.details.map((detail) => (
                    <span
                      key={detail.companyId}
                      className={`run-detail-chip ${detail.ok ? 'ok' : 'fail'}`}
                      title={detail.ok ? `${formatNumber(detail.totalJobs)} 个职位 · ${formatDuration(detail.durationMs)}` : detail.error}
                    >
                      {detail.ok ? <CheckCircle2 size={12} /> : <XCircle size={12} />}
                      {detail.companyName}
                    </span>
                  ))}
                </div>
              )}
              {latestRun.errorMessage && <div className="run-error">{latestRun.errorMessage}</div>}
            </div>
          )}

          <div className="run-history">
            <div className="run-history-title">同步记录</div>
            {recentRuns.length === 0 ? (
              <div className="empty-inline">暂无同步记录</div>
            ) : (
              recentRuns.slice(0, 6).map((run) => (
                <div key={run.id} className="run-row">
                  <span className={`run-dot ${statusTone(run.status)}`} />
                  <span className="run-trigger">{triggerLabel(run.trigger)}</span>
                  <span className="run-time">{formatDateTime(run.startedAt)}</span>
                  <span className="run-count">{formatCompact(run.totalJobs)}</span>
                  <span className={`status-badge mini ${statusTone(run.status)}`}>
                    {runStatusLabel(run.status)}
                  </span>
                </div>
              ))
            )}
          </div>
        </section>
      </div>

      <footer className="footer">
        <span>招聘脉搏 · 数据来自各公司官网公开接口，仅用于招聘趋势观察</span>
        <span>页面生成于 {formatFullDateTime(data.generatedAt)}</span>
      </footer>

      {toast && (
        <div className={`toast ${toast.tone}`} role="status">
          {toast.tone === 'success' && <CheckCircle2 size={16} />}
          {toast.tone === 'info' && <AlertTriangle size={16} />}
          {toast.tone === 'error' && <XCircle size={16} />}
          <span>{toast.message}</span>
          <button type="button" onClick={() => setToast(null)} aria-label="关闭提示">
            <X size={14} />
          </button>
        </div>
      )}
    </div>
  );
}

function SkeletonDashboard() {
  return (
    <div className="skeleton-wrap" aria-label="加载中">
      <div className="kpi-grid">
        {[0, 1, 2, 3].map((item) => (
          <div key={item} className="kpi-card skeleton">
            <span className="skeleton-line short" />
            <span className="skeleton-line large" />
            <span className="skeleton-line" />
          </div>
        ))}
      </div>
      <div className="main-grid">
        <div className="panel skeleton-panel">
          <span className="skeleton-line short" />
          <span className="skeleton-block" />
        </div>
        <div className="panel skeleton-panel">
          <span className="skeleton-line short" />
          <span className="skeleton-block" />
        </div>
      </div>
      <div className="panel skeleton-panel">
        <span className="skeleton-line short" />
        <span className="skeleton-block tall" />
      </div>
    </div>
  );
}
