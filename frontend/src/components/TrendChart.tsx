import { useEffect, useMemo, useRef } from 'react';
import * as echarts from 'echarts/core';
import type { EChartsType } from 'echarts/core';
import type { EChartsOption } from 'echarts';
import { LineChart } from 'echarts/charts';
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import type { Trend } from '../types';
import { formatCompact, formatDay, formatNumber } from '../lib/format';

echarts.use([LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer]);

interface Props {
  trend: Trend;
}

export default function TrendChart({ trend }: Props) {
  const containerRef = useRef<HTMLDivElement>(null);
  const chartRef = useRef<EChartsType | null>(null);

  const stats = useMemo(() => {
    const populatedDays = new Set<number>();
    trend.series.forEach((series) => {
      series.values.forEach((value, index) => {
        if (value !== null) populatedDays.add(index);
      });
    });
    return { populatedDays: populatedDays.size, hasData: populatedDays.size > 0 };
  }, [trend]);

  useEffect(() => {
    const element = containerRef.current;
    if (!element) return;
    const chart = echarts.init(element);
    chartRef.current = chart;
    const observer = new ResizeObserver(() => chart.resize());
    observer.observe(element);
    return () => {
      observer.disconnect();
      chart.dispose();
      chartRef.current = null;
    };
  }, []);

  useEffect(() => {
    const chart = chartRef.current;
    if (!chart) return;
    const singleSeries = trend.series.length === 1;
    const option: EChartsOption = {
      animationDuration: 650,
      color: trend.series.map((series) => series.color),
      grid: { top: 46, left: 6, right: 12, bottom: 4, containLabel: true },
      legend: {
        top: 0,
        right: 0,
        type: 'scroll',
        icon: 'roundRect',
        itemWidth: 10,
        itemHeight: 10,
        itemGap: 16,
        textStyle: { color: '#4b5563', fontSize: 11.5 },
        pageIconColor: '#6b7280',
        pageIconInactiveColor: '#d1d5db',
        pageTextStyle: { color: '#9ca3af' },
      },
      tooltip: {
        trigger: 'axis',
        backgroundColor: 'rgba(17, 24, 39, 0.94)',
        borderWidth: 0,
        padding: [10, 12],
        textStyle: { color: '#fff', fontSize: 12 },
        axisPointer: { type: 'line', lineStyle: { color: '#cbd5e1', type: 'dashed' } },
        valueFormatter: (value: unknown) => (value === null || value === undefined ? '—' : formatNumber(Number(value))),
      },
      xAxis: {
        type: 'category',
        data: trend.dates.map(formatDay),
        boundaryGap: stats.populatedDays === 1,
        axisLine: { lineStyle: { color: '#e5e7eb' } },
        axisTick: { show: false },
        axisLabel: { color: '#9ca3af', fontSize: 11, margin: 12, hideOverlap: true },
      },
      yAxis: {
        type: 'value',
        splitNumber: 4,
        axisLabel: { color: '#9ca3af', fontSize: 11, formatter: (value: number) => formatCompact(value) },
        splitLine: { lineStyle: { color: '#eef0f3', type: 'dashed' } },
      },
      series: trend.series.map((series) => ({
        name: series.name,
        type: 'line',
        data: series.values,
        smooth: 0.32,
        symbol: 'circle',
        symbolSize: stats.populatedDays <= 3 ? 9 : 6,
        showSymbol: stats.populatedDays <= 14,
        connectNulls: false,
        lineStyle: { width: 2.4, color: series.color },
        itemStyle: { color: series.color, borderColor: '#fff', borderWidth: 2 },
        emphasis: { focus: 'series' },
        areaStyle: singleSeries
          ? {
              color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
                { offset: 0, color: `${series.color}38` },
                { offset: 1, color: `${series.color}05` },
              ]),
            }
          : undefined,
      })),
    };
    chart.setOption(option, true);
  }, [trend, stats]);

  return (
    <div className="chart-shell">
      {stats.populatedDays === 1 && (
        <div className="chart-hint">
          已记录今日数据，明日起将逐步形成连续趋势曲线
        </div>
      )}
      <div ref={containerRef} className="chart-canvas" aria-label="招聘趋势折线图" />
      {!stats.hasData && (
        <div className="chart-empty">
          <span>暂无趋势数据，点击右上角「立即同步」开始采集</span>
        </div>
      )}
    </div>
  );
}
