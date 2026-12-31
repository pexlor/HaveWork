import type { DashboardResponse, ScheduleView, SyncStatusResponse, SyncTriggerResponse } from './types';

const API_BASE = (import.meta.env.VITE_API_BASE || '').replace(/\/$/, '');

async function parseError(response: Response): Promise<string> {
  try {
    const payload = (await response.json()) as { error?: string; message?: string };
    return payload.error || payload.message || `请求失败（${response.status}）`;
  } catch {
    return `请求失败（${response.status}）`;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`${API_BASE}${path}`, {
    headers: { Accept: 'application/json', ...(init?.headers || {}) },
    ...init,
  });
  if (response.status === 304) {
    return null as T;
  }
  if (!response.ok) {
    throw new Error(await parseError(response));
  }
  return (await response.json()) as T;
}

export interface DashboardQuery {
  days: number;
  company: string;
  category: string;
  groupBy: 'company' | 'category';
}

export function getDashboard(query: DashboardQuery, signal?: AbortSignal): Promise<DashboardResponse> {
  const params = new URLSearchParams({
    days: String(query.days),
    company: query.company,
    category: query.category,
    groupBy: query.groupBy,
  });
  return request<DashboardResponse>(`/api/dashboard?${params.toString()}`, { signal });
}

export function getSyncStatus(): Promise<SyncStatusResponse> {
  return request<SyncStatusResponse>('/api/sync/status');
}

export async function triggerSync(): Promise<SyncTriggerResponse> {
  const response = await fetch(`${API_BASE}/api/sync`, {
    method: 'POST',
    headers: { Accept: 'application/json' },
  });
  if (response.status === 202 || response.status === 409) {
    return (await response.json()) as SyncTriggerResponse;
  }
  if (!response.ok) {
    throw new Error(await parseError(response));
  }
  return (await response.json()) as SyncTriggerResponse;
}

export function updateSchedule(hour: number, minute: number): Promise<ScheduleView> {
  return request<ScheduleView>('/api/settings/schedule', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ hour, minute }),
  });
}
