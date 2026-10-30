import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { apiClient } from '../../api/client';
import type { components } from '../../api/schema';
import { rp, rpShort, haptic } from '../../lib/format';
import { getCategoryColor } from '../../lib/constants';

type SummaryMonth = components['schemas']['SummaryMonth'];
type SummaryResponse = components['schemas']['SummaryResponse'];
type BreakdownGroup = components['schemas']['BreakdownGroup'];

interface SummaryViewProps {
  // False while another tab is showing; the view refetches each time it becomes active again.
  active?: boolean;
  onSelectMerchant?: (merchant: string) => void;
}

// Chart series colours: categorical slots 1–2 of the data-viz reference palette, validated
// against the sheet surface (#F8F9F5): CVD ΔE 24.7, normal-vision ΔE 33.6, both ≥ 3:1 contrast.
const SERIES = [
  { key: 'spend_minor', label: 'Spent', color: '#2a78d6' },
  { key: 'income_minor', label: 'Income', color: '#eb6834' },
] as const;

function monthDate(ym: string): Date {
  const [y, m] = ym.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, 1));
}

function monthLabel(ym: string, style: 'long' | 'short' = 'long', withYear = false): string {
  return monthDate(ym).toLocaleDateString('en-GB', {
    month: style,
    ...(withYear ? { year: 'numeric' } : {}),
    timeZone: 'UTC',
  });
}

function shiftMonth(ym: string, delta: number): string {
  const d = monthDate(ym);
  d.setUTCMonth(d.getUTCMonth() + delta);
  return `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}`;
}

function signedShort(minor: number): string {
  if (minor === 0) return rpShort(0);
  return `${minor > 0 ? '+' : '−'}${rpShort(minor)}`;
}

export const SummaryView: React.FC<SummaryViewProps> = ({ active = true, onSelectMerchant }) => {
  const [month, setMonth] = useState<string | null>(null);
  const [data, setData] = useState<SummaryResponse | null>(null);
  const [loading, setLoading] = useState<boolean>(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!active) return;
    let current = true;
    setLoading(true);
    apiClient
      .GET('/api/summary', { params: { query: month ? { month } : {} } })
      .then((res) => {
        if (!current) return;
        if (res.data) {
          setData(res.data);
          setError(null);
        } else {
          setError(res.error?.message || 'Could not load the summary.');
        }
      })
      .catch((err) => {
        if (current) setError(err?.message || 'Network error');
      })
      .finally(() => {
        if (current) setLoading(false);
      });
    return () => {
      current = false;
    };
  }, [month, active]);

  const selected = data?.month ?? month;
  const canPrev = !!data?.first_month && !!selected && selected > data.first_month;
  const canNext = !!data?.latest_month && !!selected && selected < data.latest_month;
  const go = (delta: number) => {
    if (!selected) return;
    haptic();
    setMonth(shiftMonth(selected, delta));
  };

  const cur = data?.current;
  const prev = data?.previous;
  const prevName = prev ? monthLabel(prev.month) : '';

  return (
    <section className="page animate-in fade-in duration-150">
      <header className="sticky top-0 z-30 bg-paper pt-[calc(10px+var(--safe-t))] px-4 pb-2.5 flex items-center justify-between min-h-[56px]">
        <h1 className="font-display font-bold text-2xl tracking-tight m-0 text-ink">Summary</h1>
        {selected && (
          <div className="flex items-center border border-line bg-sheet rounded-full shadow-sm">
            <button
              type="button"
              onClick={() => go(-1)}
              disabled={!canPrev || loading}
              aria-label="Previous month"
              className="w-11 h-10 flex items-center justify-center rounded-l-full text-ink hover:bg-press active:bg-press disabled:text-line disabled:hover:bg-transparent transition-colors"
            >
              <ChevronLeft className="w-5 h-5" />
            </button>
            <span className="font-semibold text-[15px] min-w-[84px] text-center tabular-nums">
              {monthLabel(selected, 'short', true)}
            </span>
            <button
              type="button"
              onClick={() => go(1)}
              disabled={!canNext || loading}
              aria-label="Next month"
              className="w-11 h-10 flex items-center justify-center rounded-r-full text-ink hover:bg-press active:bg-press disabled:text-line disabled:hover:bg-transparent transition-colors"
            >
              <ChevronRight className="w-5 h-5" />
            </button>
          </div>
        )}
      </header>

      {/* Hero answer */}
      <div className="px-4 pt-1 pb-4">
        <p className="font-display text-[30px] md:text-[38px] leading-[1.12] tracking-tight font-medium my-1 text-ink">
          {error ? (
            'Could not load the summary.'
          ) : !data ? (
            'Loading summary...'
          ) : !data.has_data ? (
            'No statements imported yet.'
          ) : cur && cur.spend_minor > 0 ? (
            <>
              You spent <b className="font-bold">{rp(cur.spend_minor)}</b> in {monthLabel(cur.month)}
              {prev && prev.spend_minor > 0 ? (
                <>
                  ,{' '}
                  {(() => {
                    const pct = Math.round(((cur.spend_minor - prev.spend_minor) / prev.spend_minor) * 100);
                    if (pct === 0) return <>about the same as {prevName}</>;
                    return (
                      <>
                        {Math.abs(pct)}% {pct > 0 ? 'more' : 'less'} than {prevName}
                      </>
                    );
                  })()}
                </>
              ) : null}
              .
            </>
          ) : (
            `No spending recorded in ${monthLabel(data.month)}.`
          )}
        </p>
        {error && <p className="text-neg text-sm">{error}</p>}
      </div>

      {data?.has_data && cur && prev && (
        <>
          {/* Month at a glance */}
          <div className="grid grid-cols-2 gap-2.5 px-4">
            <StatTile label="Spent" value={cur.spend_minor} prev={prev.spend_minor} prevName={prevName} lowerIsBetter />
            <StatTile label="Income" value={cur.income_minor} prev={prev.income_minor} prevName={prevName} />
            <StatTile label="Net" value={cur.net_minor} prev={prev.net_minor} prevName={prevName} signed />
            <StatTile label="Saved" value={cur.saved_minor} prev={prev.saved_minor} prevName={prevName} signed />
          </div>

          {/* Trend */}
          <h2 className="font-display font-bold text-lg text-ink px-4 mt-8 mb-2">Spending vs income</h2>
          <div className="bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 px-4 pt-3 pb-2">
            <TrendChart trend={data.trend} selected={data.month} onSelect={(m) => setMonth(m)} />
            <TrendTable trend={data.trend} />
          </div>

          {/* Top categories */}
          <h2 className="font-display font-bold text-lg text-ink px-4 mt-8 mb-2">Top categories</h2>
          <RankedList groups={data.top_categories} total={cur.spend_minor} colorFor={(g) => getCategoryColor(g.key)} />

          {/* Top merchants */}
          <h2 className="font-display font-bold text-lg text-ink px-4 mt-8 mb-2">Top merchants</h2>
          <RankedList
            groups={data.top_merchants}
            total={cur.spend_minor}
            colorFor={(g) => getCategoryColor(g.category_name)}
            onSelect={onSelectMerchant}
          />
          <div className="h-8" />
        </>
      )}
    </section>
  );
};

interface StatTileProps {
  label: string;
  value: number;
  prev: number;
  prevName: string;
  lowerIsBetter?: boolean;
  signed?: boolean;
}

const StatTile: React.FC<StatTileProps> = ({ label, value, prev, prevName, lowerIsBetter, signed }) => {
  const delta = value - prev;
  const good = lowerIsBetter ? delta < 0 : delta > 0;
  const shown = signed && value < 0 ? `−${rp(value)}` : rp(value);
  return (
    <div className="bg-sheet border border-line rounded-2xl p-3.5 min-h-[96px] flex flex-col">
      <span className="text-[13px] font-semibold text-ink-2">{label}</span>
      <span className="font-display font-bold text-[18px] min-[400px]:text-[22px] leading-tight tracking-tight text-ink mt-1 tabular-nums whitespace-nowrap">
        {shown}
      </span>
      <span className="text-[13px] text-ink-2 mt-auto pt-1">
        {delta === 0 ? (
          <>Same as {prevName}</>
        ) : (
          <>
            <span className={good ? 'text-pos font-semibold' : 'text-neg font-semibold'}>{signedShort(delta)}</span> vs{' '}
            {prevName}
          </>
        )}
      </span>
    </div>
  );
};

interface RankedListProps {
  groups: BreakdownGroup[];
  total: number;
  colorFor: (g: BreakdownGroup) => string;
  onSelect?: (key: string) => void;
}

const RankedList: React.FC<RankedListProps> = ({ groups, total, colorFor, onSelect }) => {
  if (groups.length === 0) {
    return (
      <div className="bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 p-6 text-center text-sm text-ink-2">
        No spending this month.
      </div>
    );
  }
  return (
    <ul className="list-none m-0 p-0 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
      {groups.map((g) => {
        const c = colorFor(g);
        const share = total > 0 ? (g.amount_minor / total) * 100 : 0;
        const body = (
          <>
            <span className="w-3 h-3 rounded-[4px]" style={{ backgroundColor: c }} />
            <span className="font-semibold text-ink truncate">{g.key}</span>
            <span className="font-semibold text-ink text-right tabular-nums">{rp(g.amount_minor)}</span>
            {onSelect ? (
              <ChevronRight className="w-4 h-4 text-ink-2 col-start-4 row-span-2" />
            ) : (
              <span className="col-start-4 row-span-2" />
            )}
            <div className="col-start-2 col-end-4 flex items-center gap-2.5 text-[13px] text-ink-2">
              <div className="flex-1 h-1.5 bg-paper rounded-full overflow-hidden">
                <div
                  className="h-full rounded-full"
                  style={{ width: `${Math.min(100, Math.max(1, share))}%`, backgroundColor: c }}
                />
              </div>
              <span className="tabular-nums">{share.toFixed(1)}%</span>
              <span>{g.transaction_count}×</span>
            </div>
          </>
        );
        const cls =
          'w-full text-left bg-transparent grid grid-cols-[12px_minmax(0,1fr)_auto_18px] gap-x-3 gap-y-0.5 items-center px-4 py-3 min-h-[64px]';
        return (
          <li key={g.key} className="border-t border-line first:border-t-0">
            {onSelect ? (
              <button
                type="button"
                onClick={() => onSelect(g.key)}
                className={`${cls} hover:bg-press/60 active:bg-press transition-colors`}
              >
                {body}
              </button>
            ) : (
              <div className={cls}>{body}</div>
            )}
          </li>
        );
      })}
    </ul>
  );
};

// Round a value up to a readable step (×10ⁿ) so the half and full gridlines land on round amounts.
function niceMax(v: number): number {
  if (v <= 0) return 1;
  const exp = Math.pow(10, Math.floor(Math.log10(v)));
  for (const m of [1, 1.2, 1.6, 2, 2.4, 3, 4, 5, 6, 8, 10]) {
    if (m * exp >= v) return m * exp;
  }
  return 10 * exp;
}

// Bar with 4px rounded data-end, square at the baseline.
function barPath(x: number, y: number, w: number, h: number): string {
  if (h <= 0) return '';
  const r = Math.min(4, w / 2, h);
  return `M${x},${y + h}V${y + r}Q${x},${y} ${x + r},${y}H${x + w - r}Q${x + w},${y} ${x + w},${y + r}V${y + h}Z`;
}

interface TrendChartProps {
  trend: SummaryMonth[];
  selected: string;
  onSelect: (month: string) => void;
}

const TrendChart: React.FC<TrendChartProps> = ({ trend, selected, onSelect }) => {
  const wrapRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [hover, setHover] = useState<number | null>(null);

  useLayoutEffect(() => {
    const el = wrapRef.current;
    if (!el) return;
    const ro = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width));
    ro.observe(el);
    setWidth(el.getBoundingClientRect().width);
    return () => ro.disconnect();
  }, []);

  const height = 200;
  const pad = { top: 22, right: 4, bottom: 24, left: 52 };
  const plotW = Math.max(0, width - pad.left - pad.right);
  const plotH = height - pad.top - pad.bottom;
  const max = niceMax(Math.max(1, ...trend.flatMap((m) => [m.spend_minor, m.income_minor])));
  const y = (v: number) => pad.top + plotH - (v / max) * plotH;
  const ticks = [0, max / 2, max];

  const slot = trend.length > 0 ? plotW / trend.length : 0;
  const barW = Math.max(4, Math.min(22, (slot - 14) / 2));
  const gap = 2;
  const selIdx = trend.findIndex((m) => m.month === selected);
  const tip = hover !== null ? trend[hover] : null;

  return (
    <div>
      {/* Legend */}
      <div className="flex items-center gap-4 text-[13px] text-ink-2 mb-1" aria-hidden="true">
        {SERIES.map((s) => (
          <span key={s.key} className="inline-flex items-center gap-1.5">
            <span className="w-2.5 h-2.5 rounded-[3px]" style={{ backgroundColor: s.color }} />
            {s.label}
          </span>
        ))}
        <span className="ml-auto text-[12px]">Tap a month to open it</span>
      </div>

      <div ref={wrapRef} className="relative w-full" onMouseLeave={() => setHover(null)}>
        {width > 0 && (
          <svg
            width={width}
            height={height}
            role="img"
            aria-label={`Spending and income for ${trend.length} months`}
            className="block"
          >
            {/* Recessive grid & axis labels */}
            {ticks.map((t) => (
              <g key={t}>
                <line x1={pad.left} x2={width - pad.right} y1={y(t)} y2={y(t)} stroke="var(--line)" strokeWidth={1} />
                <text x={pad.left - 8} y={y(t)} dy="0.32em" textAnchor="end" fontSize={11} fill="var(--ink-2)">
                  {t === 0 ? '0' : rpShort(t)}
                </text>
              </g>
            ))}

            {trend.map((m, i) => {
              const cx = pad.left + slot * i + slot / 2;
              const isSel = i === selIdx;
              const dim = selIdx >= 0 && !isSel && hover !== i ? 0.45 : 1;
              const xs = [cx - gap / 2 - barW, cx + gap / 2];
              return (
                <g key={m.month}>
                  {/* Selected month band */}
                  {isSel && (
                    <rect x={cx - slot / 2 + 2} y={pad.top - 18} width={slot - 4} height={plotH + 18} rx={8} fill="var(--press)" />
                  )}
                  {SERIES.map((s, si) => {
                    const v = m[s.key];
                    return (
                      <path
                        key={s.key}
                        d={barPath(xs[si], y(v), barW, pad.top + plotH - y(v))}
                        fill={s.color}
                        opacity={dim}
                      />
                    );
                  })}
                  {/* Direct labels on the selected month only */}
                  {isSel &&
                    SERIES.map((s, si) => (
                      <text
                        key={s.key}
                        x={xs[si] + barW / 2}
                        y={y(m[s.key]) - 5}
                        textAnchor="middle"
                        fontSize={10}
                        fontWeight={600}
                        fill="var(--ink)"
                      >
                        {m[s.key] > 0 ? rpShort(m[s.key]).replace('Rp', '') : ''}
                      </text>
                    ))}
                  <text
                    x={cx}
                    y={height - 6}
                    textAnchor="middle"
                    fontSize={12}
                    fontWeight={isSel ? 700 : 500}
                    fill={isSel ? 'var(--ink)' : 'var(--ink-2)'}
                  >
                    {monthLabel(m.month, 'short')}
                  </text>
                  {/* Hit target: the whole month column */}
                  <rect
                    x={cx - slot / 2}
                    y={0}
                    width={slot}
                    height={height}
                    fill="transparent"
                    style={{ cursor: 'pointer' }}
                    onMouseEnter={() => setHover(i)}
                    onClick={() => {
                      haptic();
                      onSelect(m.month);
                    }}
                  >
                    <title>{`${monthLabel(m.month, 'long', true)}: spent ${rp(m.spend_minor)}, income ${rp(m.income_minor)}`}</title>
                  </rect>
                </g>
              );
            })}
          </svg>
        )}

        {/* Hover tooltip */}
        {tip && hover !== null && width > 0 && (
          <div
            className="pointer-events-none absolute top-0 z-10 bg-ink text-sheet rounded-xl px-3 py-2 text-[12px] leading-snug shadow-lg whitespace-nowrap"
            style={{
              left: Math.min(Math.max(pad.left + slot * hover + slot / 2, 80), width - 80),
              transform: 'translateX(-50%)',
            }}
          >
            <div className="font-semibold mb-0.5">{monthLabel(tip.month, 'long', true)}</div>
            {SERIES.map((s) => (
              <div key={s.key} className="flex items-center gap-1.5">
                <span className="w-2 h-2 rounded-[2px]" style={{ backgroundColor: s.color }} />
                <span>{s.label}</span>
                <span className="ml-auto pl-3 tabular-nums">{rp(tip[s.key])}</span>
              </div>
            ))}
            <div className="flex mt-0.5 opacity-80">
              <span>Net</span>
              <span className="ml-auto pl-3 tabular-nums">
                {tip.net_minor < 0 ? '−' : ''}
                {rp(tip.net_minor)}
              </span>
            </div>
          </div>
        )}
      </div>
    </div>
  );
};

const TrendTable: React.FC<{ trend: SummaryMonth[] }> = ({ trend }) => (
  <details className="mt-1 text-[13px]">
    <summary className="cursor-pointer text-ink-2 font-semibold min-h-[44px] flex items-center">Show as table</summary>
    <table className="w-full text-left tabular-nums mb-2">
      <thead className="text-ink-2">
        <tr>
          <th className="font-semibold py-1">Month</th>
          <th className="font-semibold py-1 text-right">Spent</th>
          <th className="font-semibold py-1 text-right">Income</th>
          <th className="font-semibold py-1 text-right">Net</th>
        </tr>
      </thead>
      <tbody>
        {trend.map((m) => (
          <tr key={m.month} className="border-t border-line">
            <td className="py-1.5">{monthLabel(m.month, 'short', true)}</td>
            <td className="py-1.5 text-right">{rp(m.spend_minor)}</td>
            <td className="py-1.5 text-right">{rp(m.income_minor)}</td>
            <td className="py-1.5 text-right">
              {m.net_minor < 0 ? '−' : ''}
              {rp(m.net_minor)}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  </details>
);
