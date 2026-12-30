export const CATEGORY_COLORS: Record<string, string> = {
  技术: '#2563eb',
  产品: '#8b5cf6',
  运营: '#f97316',
  设计: '#ec4899',
  数据: '#06b6d4',
  市场与销售: '#ef4444',
  职能: '#64748b',
  内容: '#84cc16',
  其他: '#94a3b8',
};

export const CATEGORY_SOFT: Record<string, string> = {
  技术: '#eff6ff',
  产品: '#f5f3ff',
  运营: '#fff7ed',
  设计: '#fdf2f8',
  数据: '#ecfeff',
  市场与销售: '#fef2f2',
  职能: '#f1f5f9',
  内容: '#f7fee7',
  其他: '#f8fafc',
};

export function categoryColor(name: string): string {
  return CATEGORY_COLORS[name] || '#64748b';
}

export function categorySoft(name: string): string {
  return CATEGORY_SOFT[name] || '#f1f5f9';
}
