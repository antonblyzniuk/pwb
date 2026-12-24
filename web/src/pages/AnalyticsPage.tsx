import type { ComponentChildren } from 'preact';
import { useState, useEffect, useMemo } from 'preact/hooks';
import { queries, useQuery } from '../lib/query';
import { BarChart2, Globe, Monitor, Smartphone, Tablet, Bot, TrendingUp, Users, Eye, Zap, RefreshCw, Clock, ArrowDownToLine, FileDown, Mail } from '../components/Icons';
import { pwbUnitsApi } from '../api/pwbunits';
import { AreaChart, Donut, type Series } from '../components/Charts';
import { DashboardLayout } from '../components/layout/DashboardLayout';
import { useThemeStore } from '../store/themeStore';
import type { AnalyticsData } from '../types/api';

// ─── Colour tokens ────────────────────────────────────────────────────────────

const WEB_COLOR  = '#a78bfa'; // violet-400
const API_COLOR  = '#34d399'; // emerald-400
const DEVICE_COLORS: Record<string, string> = {
  desktop: '#60a5fa',  // blue-400
  mobile:  '#f472b6',  // pink-400
  tablet:  '#fbbf24',  // amber-400
  bot:     '#6b7280',  // gray-500
  unknown: '#94a3b8',  // slate-400
};

// ─── Helpers ──────────────────────────────────────────────────────────────────

function fmt(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000)     return `${(n / 1_000).toFixed(1)}K`;
  return String(n);
}

function fmtDate(iso: string, period: number): string {
  const d = new Date(iso);
  if (period <= 7) return d.toLocaleDateString('en', { weekday: 'short', month: 'short', day: 'numeric' });
  return d.toLocaleDateString('en', { month: 'short', day: 'numeric' });
}

// ─── Stat card ────────────────────────────────────────────────────────────────

function StatCard({
  label, value, icon, accent, unit,
}: {
  label: string;
  value: number;
  icon: ComponentChildren;
  accent: string;
  unit?: string;
}) {
  return (
    <div className="bg-white dark:bg-slate-900 rounded-xl border border-slate-200 dark:border-slate-800 p-4 flex items-center gap-4">
      <div className={`h-10 w-10 rounded-lg flex items-center justify-center shrink-0 ${accent}`}>
        {icon}
      </div>
      <div>
        <p className="text-2xl font-bold text-slate-900 dark:text-slate-100">
          {fmt(value)}{unit && <span className="text-base font-normal text-slate-400 ml-0.5">{unit}</span>}
        </p>
        <p className="text-xs text-slate-500 dark:text-slate-500 mt-0.5">{label}</p>
      </div>
    </div>
  );
}

// ─── Empty / skeleton states ──────────────────────────────────────────────────

function EmptyUnits() {
  return (
    <div className="flex flex-col items-center justify-center py-24 text-center">
      <BarChart2 className="h-12 w-12 text-slate-300 dark:text-slate-700 mb-4" />
      <p className="text-slate-600 dark:text-slate-400 font-medium">No PWBUnits yet</p>
      <p className="text-slate-400 dark:text-slate-600 text-sm mt-1">Create your first PWBUnit to start tracking analytics.</p>
    </div>
  );
}

function EmptyData() {
  return (
    <div className="flex flex-col items-center justify-center py-20 text-center">
      <TrendingUp className="h-12 w-12 text-slate-300 dark:text-slate-700 mb-4" />
      <p className="text-slate-600 dark:text-slate-400 font-medium">No views recorded yet</p>
      <p className="text-slate-400 dark:text-slate-600 text-sm mt-1">Share your PWBUnit link and views will appear here.</p>
    </div>
  );
}

// ─── Custom tooltip for area chart ───────────────────────────────────────────

function ChartTooltip({ label, series, index }: { label: string; series: Series[]; index: number }) {
  return (
    <div className="bg-slate-800 dark:bg-slate-900 border border-slate-700 rounded-lg px-3 py-2 shadow-xl text-xs">
      <p className="text-slate-300 mb-1.5">{label}</p>
      {series.map((s) => (
        <div key={s.name} className="flex items-center gap-2">
          <span className="h-2 w-2 rounded-full shrink-0" style={{ background: s.color }} />
          <span className="text-slate-400 capitalize">{s.name}:</span>
          <span className="text-white font-semibold">{s.values[index]}</span>
        </div>
      ))}
    </div>
  );
}

// ─── Device icon helper ───────────────────────────────────────────────────────

function DeviceIcon({ type }: { type: string }) {
  const cls = 'h-3.5 w-3.5 shrink-0';
  if (type === 'mobile')  return <Smartphone className={cls} />;
  if (type === 'tablet')  return <Tablet className={cls} />;
  if (type === 'bot')     return <Bot className={cls} />;
  if (type === 'desktop') return <Monitor className={cls} />;
  return <Globe className={cls} />;
}

// ─── Main analytics content ───────────────────────────────────────────────────

function AnalyticsContent({ unitName, period }: { unitName: string; period: number }) {
  const { data, isLoading } = useQuery<AnalyticsData>({
    queryKey: ['analytics', unitName, period],
    queryFn: () => pwbUnitsApi.analytics(unitName, period),
    staleTime: 1000 * 60 * 3,
  });

  const series = useMemo<Series[]>(() => {
    const days = data?.views_over_time ?? [];
    return [
      { name: 'Web', color: WEB_COLOR, values: days.map((d) => d.web) },
      { name: 'API', color: API_COLOR, values: days.map((d) => d.api) },
    ];
  }, [data]);

  const { theme } = useThemeStore();
  const isDark = theme === 'dark';

  const gridColor  = isDark ? 'rgba(148,163,184,0.08)' : 'rgba(15,23,42,0.06)';
  const axisColor  = isDark ? '#475569' : '#94a3b8';
  const tickColor  = isDark ? '#64748b' : '#94a3b8';

  if (isLoading) {
    return (
      <div className="space-y-4 animate-pulse">
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
          {[...Array(4)].map((_, i) => (
            <div key={i} className="h-20 rounded-xl bg-slate-200 dark:bg-slate-800" />
          ))}
        </div>
        <div className="h-64 rounded-xl bg-slate-200 dark:bg-slate-800" />
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 items-start">
          <div className="h-48 rounded-xl bg-slate-200 dark:bg-slate-800" />
          <div className="h-48 rounded-xl bg-slate-200 dark:bg-slate-800" />
        </div>
      </div>
    );
  }

  if (!data || data.total_views === 0) return <EmptyData />;

  // Build device bar data
  const deviceData = Object.entries(data.by_device)
    .filter(([, v]) => v > 0)
    .sort(([, a], [, b]) => b - a)
    .map(([name, value]) => ({ name, value }));

  // Pie data
  const pieData = [
    { name: 'Web', value: data.web_views, color: WEB_COLOR },
    { name: 'API', value: data.api_views, color: API_COLOR },
  ].filter((d) => d.value > 0);

  const totalForPct = data.total_views || 1;

  // Tick density for x-axis
  const tickEvery = data.views_over_time.length <= 7 ? 1
    : data.views_over_time.length <= 30 ? 5 : 10;

  return (
    <div className="space-y-5">
      {/* All-time callout */}
      {data.all_time_total > data.total_views && (
        <p className="text-xs text-slate-400 dark:text-slate-600">
          All-time total: <span className="font-semibold text-slate-500 dark:text-slate-400">{fmt(data.all_time_total)}</span> views
        </p>
      )}

      {/* Stat cards */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <StatCard
          label={`Views (${period}d)`}
          value={data.total_views}
          icon={<Eye className="h-5 w-5 text-violet-400" />}
          accent="bg-violet-500/10"
        />
        <StatCard
          label="Unique visitors"
          value={data.unique_visitors}
          icon={<Users className="h-5 w-5 text-emerald-400" />}
          accent="bg-emerald-500/10"
        />
        <StatCard
          label="Web visits"
          value={data.web_views}
          icon={<Globe className="h-5 w-5 text-blue-400" />}
          accent="bg-blue-500/10"
        />
        <StatCard
          label="API reads"
          value={data.api_views}
          icon={<Zap className="h-5 w-5 text-amber-400" />}
          accent="bg-amber-500/10"
        />
      </div>

      {/* Area chart */}
      <div className="bg-white dark:bg-slate-900 rounded-xl border border-slate-200 dark:border-slate-800 p-4">
        <p className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-4">Views over time</p>
        <AreaChart
          series={series}
          count={data.views_over_time.length}
          label={(i) => fmtDate(data.views_over_time[i].date, period)}
          labelEvery={tickEvery}
          colors={{ grid: gridColor, axis: axisColor, text: tickColor }}
          tooltip={(i) => (
            <ChartTooltip label={fmtDate(data.views_over_time[i].date, period)} series={series} index={i} />
          )}
        />
      </div>

      {/* Source + Device side by side */}
      <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 items-start">
        {/* Source breakdown */}
        <div className="bg-white dark:bg-slate-900 rounded-xl border border-slate-200 dark:border-slate-800 p-4">
          <p className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-4">Traffic source</p>
          {pieData.length > 0 ? (
            <div className="flex items-center gap-4">
              <Donut parts={pieData} />
              <div className="space-y-2 flex-1">
                {pieData.map((d) => (
                  <div key={d.name} className="flex items-center gap-2 text-sm">
                    <span className="h-2.5 w-2.5 rounded-full shrink-0" style={{ background: d.color }} />
                    <span className="text-slate-600 dark:text-slate-400 flex-1">{d.name}</span>
                    <span className="font-semibold text-slate-800 dark:text-slate-200">{fmt(d.value)}</span>
                    <span className="text-slate-400 dark:text-slate-600 text-xs w-10 text-right">
                      {Math.round((d.value / totalForPct) * 100)}%
                    </span>
                  </div>
                ))}
              </div>
            </div>
          ) : (
            <p className="text-sm text-slate-400 dark:text-slate-600 py-8 text-center">No data</p>
          )}
        </div>

        {/* Device breakdown */}
        <div className="bg-white dark:bg-slate-900 rounded-xl border border-slate-200 dark:border-slate-800 p-4">
          <p className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-4">Devices</p>
          {deviceData.length > 0 ? (
            <div className="space-y-2.5">
              {deviceData.map((d) => {
                const pct = Math.round((d.value / totalForPct) * 100);
                const color = DEVICE_COLORS[d.name] ?? DEVICE_COLORS.unknown;
                return (
                  <div key={d.name} className="flex items-center gap-2 text-sm">
                    <span style={{ color }} className="shrink-0"><DeviceIcon type={d.name} /></span>
                    <span className="text-slate-600 dark:text-slate-400 capitalize w-16 shrink-0">{d.name}</span>
                    <div className="flex-1 h-1.5 bg-slate-100 dark:bg-slate-800 rounded-full overflow-hidden">
                      <div className="h-full rounded-full" style={{ width: `${pct}%`, background: color }} />
                    </div>
                    <span className="font-semibold text-slate-700 dark:text-slate-300 w-8 text-right">{fmt(d.value)}</span>
                  </div>
                );
              })}
            </div>
          ) : (
            <p className="text-sm text-slate-400 dark:text-slate-600 py-8 text-center">No data</p>
          )}
        </div>
      </div>

      {/* Top referrers */}
      {data.top_referrers.length > 0 && (
        <div className="bg-white dark:bg-slate-900 rounded-xl border border-slate-200 dark:border-slate-800 p-4">
          <p className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-4">Top referrers</p>
          <div className="space-y-2">
            {data.top_referrers.map((r, i) => {
              const pct = Math.round((r.count / data.top_referrers[0].count) * 100);
              return (
                <div key={r.referrer} className="flex items-center gap-3 text-sm">
                  <span className="text-slate-400 dark:text-slate-600 w-4 text-right shrink-0 text-xs">{i + 1}</span>
                  <span className="text-slate-600 dark:text-slate-400 flex-1 truncate font-mono text-xs">{r.referrer}</span>
                  <div className="w-24 h-1.5 bg-slate-100 dark:bg-slate-800 rounded-full overflow-hidden shrink-0">
                    <div className="h-full bg-violet-400 rounded-full" style={{ width: `${pct}%` }} />
                  </div>
                  <span className="font-semibold text-slate-700 dark:text-slate-300 w-8 text-right shrink-0">{fmt(r.count)}</span>
                </div>
              );
            })}
          </div>
        </div>
      )}

      {/* ── Engagement metrics ─────────────────────────────────────────────── */}
      {data.engagement && data.engagement.total_sessions > 0 && (
        <>
          <div className="flex items-center gap-3 pt-1">
            <p className="text-sm font-semibold text-slate-700 dark:text-slate-300 shrink-0">Visitor engagement</p>
            <div className="flex-1 h-px bg-slate-200 dark:bg-slate-800" />
            <span className="text-xs text-slate-400 dark:text-slate-600 shrink-0">{data.engagement.total_sessions} session{data.engagement.total_sessions !== 1 ? 's' : ''}</span>
          </div>
          {/* Engagement stat cards */}
          <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
            {data.engagement.avg_time_on_page !== null && (
              <StatCard
                label="Avg time on page"
                value={data.engagement.avg_time_on_page}
                icon={<Clock className="h-5 w-5 text-cyan-400" />}
                accent="bg-cyan-500/10"
                unit="s"
              />
            )}
            {data.engagement.avg_scroll_depth !== null && (
              <StatCard
                label="Avg scroll depth"
                value={data.engagement.avg_scroll_depth}
                icon={<ArrowDownToLine className="h-5 w-5 text-indigo-400" />}
                accent="bg-indigo-500/10"
                unit="%"
              />
            )}
            <StatCard
              label="PDF downloads"
              value={data.engagement.pdf_downloads}
              icon={<FileDown className="h-5 w-5 text-orange-400" />}
              accent="bg-orange-500/10"
            />
            <StatCard
              label="Email clicks"
              value={data.engagement.email_clicks}
              icon={<Mail className="h-5 w-5 text-rose-400" />}
              accent="bg-rose-500/10"
            />
          </div>

          {/* Sections viewed + Links clicked */}
          {(data.engagement.top_sections.length > 0 || data.engagement.top_links_clicked.length > 0) && (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 items-start">
              {data.engagement.top_sections.length > 0 && (
                <div className="bg-white dark:bg-slate-900 rounded-xl border border-slate-200 dark:border-slate-800 p-4">
                  <p className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-4">Sections viewed</p>
                  <div className="space-y-2">
                    {data.engagement.top_sections.map((s, i) => {
                      const pct = Math.round((s.count / data.engagement!.top_sections[0].count) * 100);
                      return (
                        <div key={s.section} className="flex items-center gap-2 text-sm">
                          <span className="text-slate-400 dark:text-slate-600 w-4 text-right text-xs shrink-0">{i + 1}</span>
                          <span className="text-slate-600 dark:text-slate-400 flex-1 capitalize">{s.section}</span>
                          <div className="w-20 h-1.5 bg-slate-100 dark:bg-slate-800 rounded-full overflow-hidden shrink-0">
                            <div className="h-full bg-indigo-400 rounded-full" style={{ width: `${pct}%` }} />
                          </div>
                          <span className="font-semibold text-slate-700 dark:text-slate-300 w-8 text-right shrink-0">{fmt(s.count)}</span>
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}
              {data.engagement.top_links_clicked.length > 0 && (
                <div className="bg-white dark:bg-slate-900 rounded-xl border border-slate-200 dark:border-slate-800 p-4">
                  <p className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-4">Links clicked</p>
                  <div className="space-y-2">
                    {data.engagement.top_links_clicked.map((l, i) => {
                      const pct = Math.round((l.count / data.engagement!.top_links_clicked[0].count) * 100);
                      return (
                        <div key={l.link} className="flex items-center gap-2 text-sm">
                          <span className="text-slate-400 dark:text-slate-600 w-4 text-right text-xs shrink-0">{i + 1}</span>
                          <span className="text-slate-600 dark:text-slate-400 flex-1 truncate font-mono text-xs">{l.link}</span>
                          <div className="w-20 h-1.5 bg-slate-100 dark:bg-slate-800 rounded-full overflow-hidden shrink-0">
                            <div className="h-full bg-amber-400 rounded-full" style={{ width: `${pct}%` }} />
                          </div>
                          <span className="font-semibold text-slate-700 dark:text-slate-300 w-8 text-right shrink-0">{fmt(l.count)}</span>
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}
            </div>
          )}

          {/* Language + Timezone breakdown */}
          {(data.engagement.by_language.length > 0 || data.engagement.by_timezone.length > 0) && (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 items-start">
              {data.engagement.by_language.length > 0 && (
                <div className="bg-white dark:bg-slate-900 rounded-xl border border-slate-200 dark:border-slate-800 p-4">
                  <p className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-4">Languages</p>
                  <div className="space-y-2">
                    {data.engagement.by_language.map((l) => (
                      <div key={l.language} className="flex items-center gap-2 text-sm">
                        <span className="text-slate-600 dark:text-slate-400 flex-1 font-mono text-xs">{l.language}</span>
                        <span className="font-semibold text-slate-700 dark:text-slate-300">{fmt(l.count)}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}
              {data.engagement.by_timezone.length > 0 && (
                <div className="bg-white dark:bg-slate-900 rounded-xl border border-slate-200 dark:border-slate-800 p-4">
                  <p className="text-sm font-semibold text-slate-700 dark:text-slate-300 mb-4">Timezones</p>
                  <div className="space-y-2">
                    {data.engagement.by_timezone.map((t) => (
                      <div key={t.timezone} className="flex items-center gap-2 text-sm">
                        <span className="text-slate-600 dark:text-slate-400 flex-1 font-mono text-xs truncate">{t.timezone}</span>
                        <span className="font-semibold text-slate-700 dark:text-slate-300">{fmt(t.count)}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}
        </>
      )}
    </div>
  );
}

// ─── Page ─────────────────────────────────────────────────────────────────────

const PERIODS = [
  { label: '7d',  value: 7  },
  { label: '30d', value: 30 },
  { label: '90d', value: 90 },
];

export function AnalyticsPage() {
  const [selectedUnit, setSelectedUnit] = useState<string>('');
  const [period, setPeriod] = useState(30);
  const [refreshing, setRefreshing] = useState(false);

  const { data: unitsData, isLoading: unitsLoading, isError: unitsError } = useQuery({
    queryKey: ['pwbunits'],
    queryFn: () => pwbUnitsApi.list(),
  });

  const units = unitsData?.results ?? [];

  // Auto-select when only one unit or on first load
  useEffect(() => {
    if (units.length > 0 && !selectedUnit) {
      setSelectedUnit(units[0].unit_name);
    }
  }, [units, selectedUnit]);

  const handleRefresh = async () => {
    setRefreshing(true);
    try {
      await queries.invalidate(['analytics', selectedUnit, period]);
    } finally {
      setRefreshing(false);
    }
  };

  return (
    <DashboardLayout>
      <div className="page-enter space-y-6">
        {/* Header */}
        <div className="flex flex-col sm:flex-row sm:items-center gap-3">
          <div className="flex-1">
            <h1 className="text-xl font-bold text-slate-900 dark:text-slate-100">Analytics</h1>
            <p className="text-sm text-slate-500 dark:text-slate-500 mt-0.5">Track views and visitors for your PWBUnits</p>
          </div>

          {/* Controls */}
          {units.length > 0 && (
            <div className="flex items-center gap-2 flex-wrap">
              {/* Refresh */}
              <button
                onClick={handleRefresh}
                disabled={refreshing || !selectedUnit}
                className="flex items-center gap-1.5 px-3 py-2 text-sm rounded-lg border border-slate-200 dark:border-slate-700
                  bg-white dark:bg-slate-900 text-slate-500 dark:text-slate-400
                  hover:bg-slate-50 dark:hover:bg-slate-800 hover:text-slate-700 dark:hover:text-slate-300
                  disabled:opacity-40 transition-colors"
                title="Refresh data"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${refreshing ? 'animate-spin' : ''}`} />
                <span className="hidden sm:inline">Refresh</span>
              </button>
              {/* Unit selector */}
              {units.length > 1 && (
                <select
                  value={selectedUnit}
                  onChange={(e) => setSelectedUnit(e.currentTarget.value)}
                  className="text-sm rounded-lg border border-slate-200 dark:border-slate-700
                    bg-white dark:bg-slate-900 text-slate-700 dark:text-slate-300
                    px-3 py-2 focus:outline-none focus:ring-2 focus:ring-primary-500/50"
                >
                  {units.map((u) => (
                    <option key={u.unit_name} value={u.unit_name}>
                      /{u.unit_name}
                    </option>
                  ))}
                </select>
              )}

              {/* Period selector */}
              <div className="flex rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden">
                {PERIODS.map((p) => (
                  <button
                    key={p.value}
                    onClick={() => setPeriod(p.value)}
                    className={`px-3 py-1.5 text-sm font-medium transition-colors ${
                      period === p.value
                        ? 'bg-primary-600 text-white'
                        : 'bg-white dark:bg-slate-900 text-slate-500 dark:text-slate-400 hover:bg-slate-50 dark:hover:bg-slate-800'
                    }`}
                  >
                    {p.label}
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>

        {/* Single unit label */}
        {units.length === 1 && selectedUnit && (
          <p className="text-xs text-slate-400 dark:text-slate-600 -mt-4">
            Showing data for <span className="font-mono text-slate-500 dark:text-slate-500">/{selectedUnit}</span>
          </p>
        )}

        {/* Content */}
        {unitsLoading ? (
          <div className="space-y-4 animate-pulse">
            <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
              {[...Array(4)].map((_, i) => <div key={i} className="h-20 rounded-xl bg-slate-200 dark:bg-slate-800" />)}
            </div>
            <div className="h-64 rounded-xl bg-slate-200 dark:bg-slate-800" />
          </div>
        ) : unitsError ? (
          <div className="flex flex-col items-center justify-center py-24 text-center">
            <p className="text-slate-600 dark:text-slate-400 font-medium">Failed to load units</p>
            <p className="text-slate-400 dark:text-slate-600 text-sm mt-1">
              Please refresh the page.
            </p>
          </div>
        ) : units.length === 0 ? (
          <EmptyUnits />
        ) : selectedUnit ? (
          <AnalyticsContent unitName={selectedUnit} period={period} />
        ) : null}
      </div>
    </DashboardLayout>
  );
}
