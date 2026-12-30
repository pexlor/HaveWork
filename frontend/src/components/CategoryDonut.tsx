import { useEffect, useMemo, useRef } from 'react';
import * as echarts from 'echarts/core';
import type { EChartsType } from 'echarts/core';
import type { EChartsOption } from 'echarts';
import { PieChart } from 'echarts/charts';
import { TooltipComponent } from 'echarts/components';
import { CanvasRenderer } from 'echarts/renderers';
import type { CategoryStat } from '../types';
import { categoryColor, categorySoft } from '../lib/colors';
import { formatNumber } from '../lib/format';

echarts.use([PieChart, TooltipComponent, CanvasRenderer]);

interface Props {
  categories: CategoryStat[];
  selectedCategory: string;
  onSelect: (name: string) => void;
}

export default function CategoryDonut({ categories, selectedCategory, onSelect }: Props) {
  const containerRef = useRef<HTMLDivElement>(null);
  const chartRef = useRef<EChartsType | null>(null);
  const onSelectRef = useRef(onSelect);
  onSelectRef.current = onSelect;

  const display = useMemo(() => categories.filter((item) => item.count > 0), [categories]);
  const total = useMemo(() => display.reduce((sum, item) => sum + item.count, 0), [display]);
  const selectedItem = selectedCategory === 'all' ? null : display.find((item) => item.name === selectedCategory);

  useEffect(() => {
    const element = containerRef.current;
    if (!element) return;
    const chart = echarts.init(element);
    chartRef.current = chart;
    chart.on('click', (params) => {
      if (typeof params.name === 'string') onSelectRef.current(params.name);
    });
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
    const option: EChartsOption = {
      animationDuration: 600,
      tooltip: {
        trigger: 'item',
        backgroundColor: 'rgba(17, 24, 39, 0.94)',
        borderWidth: 0,
        padding: [9, 12],
        textStyle: { color: '#fff', fontSize: 12 },
        formatter: (params: unknown) => {
          const item = params as { name: string; value: number; percent: number };
          return `<div style="display:flex;align-items:center;gap:8px"><span style="width:8px;height:8px;border-radius:50%;background:${categoryColor(item.name)}"></span><span>${item.name}</span><strong style="margin-left:auto">${formatNumber(item.value)}</strong><span style="opacity:.65">${item.percent}%</span></div>`;
        },
      },
      series: [
        {
          type: 'pie',
          radius: ['61%', '85%'],
          center: ['50%', '50%'],
          avoidLabelOverlap: false,
          padAngle: 1.2,
          itemStyle: { borderColor: '#fff', borderWidth: 2, borderRadius: 5 },
          label: { show: false },
          labelLine: { show: false },
          emphasis: { scale: true, scaleSize: 4 },
          data: display.map((item) => ({
            name: item.name,
            value: item.count,
            itemStyle: { color: categoryColor(item.name) },
          })),
        },
      ],
    };
    chart.setOption(option, true);
  }, [display]);

  if (display.length === 0) {
    return <div className="empty-block">暂无岗位分类数据</div>;
  }

  return (
    <div className="donut-card-content">
      <div className="donut-chart-area">
        <div ref={containerRef} className="donut-canvas" aria-label="岗位类型分布环形图" />
        <div className="donut-center">
          <strong>{formatNumber(selectedItem ? selectedItem.count : total)}</strong>
          <span>{selectedItem ? selectedItem.name : '在招职位'}</span>
        </div>
      </div>
      <div className="breakdown-list">
        {display.map((item) => {
          const active = selectedCategory === item.name;
          return (
            <button
              type="button"
              key={item.name}
              className={`breakdown-row ${active ? 'active' : ''}`}
              onClick={() => onSelect(item.name)}
              aria-pressed={active}
            >
              <span className="breakdown-name">
                <i style={{ background: categoryColor(item.name) }} />
                {item.name}
              </span>
              <span className="breakdown-track" style={{ background: categorySoft(item.name) }}>
                <span
                  className="breakdown-fill"
                  style={{ width: `${Math.max(item.share, 2)}%`, background: categoryColor(item.name) }}
                />
              </span>
              <span className="breakdown-count">{formatNumber(item.count)}</span>
              <span className="breakdown-percent">{item.share.toFixed(1)}%</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}
