import React, { useState, useEffect } from 'react';
import { ChevronRight, ChevronDown, ArrowLeft } from 'lucide-react';
import { apiClient } from '../../api/client';
import { MonthPicker } from '../../components/MonthPicker';
import { BottomSheet } from '../../components/BottomSheet';
import { rp, rpShort, fmtShort, haptic } from '../../lib/format';
import { getCategoryColor, getPeriods, monthPeriod, MONTH_KEY_PREFIX } from '../../lib/constants';

interface DrillPathSegment {
  level: 'cat' | 'plat' | 'merch';
  value: string;
}

interface BreakdownViewProps {
  onSelectMerchant?: (merchant: string) => void;
}

const LEVELS: Record<string, string> = {
  cat: 'Category',
  plat: 'Platform',
  merch: 'Merchant',
};

const API_LEVEL_MAP: Record<string, 'category' | 'platform' | 'merchant'> = {
  cat: 'category',
  plat: 'platform',
  merch: 'merchant',
};

// True when a YYYY-MM-DD date is the last day of its month.
function isMonthEnd(iso: string): boolean {
  const [y, m, d] = iso.split('-').map(Number);
  return new Date(y, m, 0).getDate() === d;
}

export const BreakdownView: React.FC<BreakdownViewProps> = ({ onSelectMerchant }) => {
  const periods = getPeriods();
  const [selectedPeriodKey, setSelectedPeriodKey] = useState<string>('sept2026');
  const [level, setLevel] = useState<'cat' | 'plat' | 'merch'>('cat');
  const [path, setPath] = useState<DrillPathSegment[]>([]);
  const [compare, setCompare] = useState<boolean>(true);
  const [includeOneOffs, setIncludeOneOffs] = useState<boolean>(false);

  // Sheets
  const [filterSheetOpen, setFilterSheetOpen] = useState<boolean>(false);
  const [notCountedSheetOpen, setNotCountedSheetOpen] = useState<boolean>(false);

  // Data fetching
  const currentPeriod = selectedPeriodKey.startsWith(MONTH_KEY_PREFIX)
    ? monthPeriod(selectedPeriodKey.slice(MONTH_KEY_PREFIX.length))
    : periods.find((p) => p.key === selectedPeriodKey) || periods[0];
  const [from, to] = currentPeriod.getRange();
  // The chosen month (YYYY-MM) when the period is exactly one calendar month, so the picker can
  // highlight it whether it came from a preset or from the picker.
  const selectedMonth = from.slice(0, 7) === to.slice(0, 7) && from.endsWith('-01') && isMonthEnd(to) ? from.slice(0, 7) : null;

  // Active level calculation: if path has items, drill to platform or merchant
  const currentLvl: 'cat' | 'plat' | 'merch' =
    path.length === 0 ? level : path[path.length - 1].level === 'cat' ? 'plat' : 'merch';

  const [breakdownData, setBreakdownData] = useState<any>(null);
  const [notCountedData, setNotCountedData] = useState<any>(null);
  const [loading, setLoading] = useState<boolean>(true);

  // Build API path string e.g. "cat:Food,plat:GoFood"
  const apiPath = path.map((p) => `${p.level}:${p.value}`).join(',');

  // Browser history sync for back button navigation
  useEffect(() => {
    const handlePopState = (e: PopStateEvent) => {
      if (e.state?.tab) return; // entry belongs to another tab; keep the drill path
      if (e.state && Array.isArray(e.state.path)) {
        setPath(e.state.path);
      } else {
        setPath([]);
      }
    };
    window.addEventListener('popstate', handlePopState);
    return () => window.removeEventListener('popstate', handlePopState);
  }, []);

  const pushDrill = (nextLevel: 'cat' | 'plat' | 'merch', value: string) => {
    if (nextLevel === 'merch') {
      if (onSelectMerchant) {
        onSelectMerchant(value);
      }
      return;
    }
    haptic();
    const nextPath = [...path, { level: nextLevel, value }];
    setPath(nextPath);
    window.history.pushState({ path: nextPath }, '');
    window.scrollTo({ top: 0, behavior: 'smooth' });
  };

  const handleBack = () => {
    haptic();
    // Only use the browser history when its current entry is this drill level;
    // otherwise (e.g. after visiting another tab) step back in-app.
    const hs = window.history.state;
    if (hs && Array.isArray(hs.path) && hs.path.length === path.length) {
      window.history.back();
    } else {
      setPath(path.slice(0, -1));
    }
  };

  // Fetch breakdown
  useEffect(() => {
    let active = true;
    setLoading(true);

    const fetchData = async () => {
      try {
        const queryParams: any = {
          from,
          to,
          level: API_LEVEL_MAP[currentLvl],
          compare,
          include_oneoffs: includeOneOffs,
        };
        if (apiPath) {
          queryParams.path = apiPath;
        }

        const [bdRes, ncRes] = await Promise.all([
          apiClient.GET('/api/breakdown', { params: { query: queryParams } }),
          apiClient.GET('/api/not-counted', { params: { query: { from, to } } }),
        ]);

        if (active) {
          if (bdRes.data) {
            setBreakdownData(bdRes.data);
          }
          if (ncRes.data) {
            setNotCountedData(ncRes.data);
          }
          setLoading(false);
        }
      } catch (err) {
        console.error('Failed to load breakdown data', err);
        if (active) setLoading(false);
      }
    };

    fetchData();
    return () => {
      active = false;
    };
  }, [from, to, currentLvl, apiPath, compare, includeOneOffs]);

  const groups = breakdownData?.groups || [];
  const total = breakdownData?.total_spend || 0;
  const count = breakdownData?.transaction_count || 0;
  const prevTotal = breakdownData?.previous_total_spend;
  const deltaPct: number | null = breakdownData?.percentage_change ?? null;

  const topGroup = groups[0];
  const canDrill = currentLvl !== 'merch';
  const shade = (index: number) => (currentLvl === 'cat' ? 1 : Math.max(0.45, 1 - index * 0.08));

  const notCountedTotal = notCountedData?.total_not_counted || 0;
  const excludedOneOffs = notCountedData?.excluded_oneoffs || 0;

  return (
    <section className="page animate-in fade-in duration-150">
      {/* Header */}
      <header className="sticky top-0 z-30 bg-paper pt-[calc(10px+var(--safe-t))] px-4 pb-2.5 flex items-center justify-between min-h-[56px] border-b border-transparent">
        <h1 className="font-display font-bold text-2xl tracking-tight m-0 text-ink">Spending</h1>
        <button
          type="button"
          onClick={() => {
            haptic();
            setFilterSheetOpen(true);
          }}
          className="border border-line bg-sheet rounded-full px-3.5 py-2 font-semibold text-[15px] inline-flex items-center gap-1.5 min-h-[40px] hover:bg-press active:bg-press transition-colors shadow-sm"
        >
          <span>
            {currentPeriod.label}
            {path.length === 0 ? ` · ${LEVELS[level]}` : ''}
          </span>
          <ChevronDown className="w-4 h-4 text-ink-2" />
        </button>
      </header>

      {/* Hero */}
      <div className="px-4 pt-1 pb-4">
        {/* Drillbar */}
        {path.length > 0 && (
          <div className="flex items-center gap-1 -ml-2.5 mb-1.5">
            <button
              type="button"
              onClick={handleBack}
              className="text-focus font-semibold flex items-center gap-0.5 min-h-[44px] px-2.5 rounded-xl hover:bg-press active:bg-press transition-colors"
            >
              <ArrowLeft className="w-5 h-5 stroke-[2.2]" />
              <span>{path.length > 1 ? path[path.length - 2].value : 'All'}</span>
            </button>
            <span className="text-ink-2 text-sm truncate">
              › {path[path.length - 1].value}, by {LEVELS[currentLvl].toLowerCase()}
            </span>
          </div>
        )}

        {/* Hero answer */}
        <p className="font-display text-[30px] md:text-[38px] leading-[1.12] tracking-tight font-medium my-1 text-ink">
          {topGroup ? (
            <>
              <b className="font-bold">{topGroup.key}</b> took{' '}
              {Math.round((topGroup.amount_minor / (total || 1)) * 100)}%
              {path.length > 0 ? ` of ${path[path.length - 1].value}` : ' of your spending'}.
            </>
          ) : loading ? (
            'Loading spending...'
          ) : (
            'No spending in this period yet.'
          )}
        </p>

        {/* Total & delta */}
        <p className="text-ink-2 text-[15px] mb-4">
          <strong className="text-ink font-semibold">{rp(total)}</strong> · {count} transactions
          {compare && prevTotal !== undefined && prevTotal !== null && prevTotal > 0 && deltaPct !== null && (
            <>
              {' · '}
              <strong className={deltaPct > 0 ? 'text-neg font-semibold' : 'text-pos font-semibold'}>
                {deltaPct > 0 ? '+' : ''}
                {Math.round(deltaPct)}%
              </strong>{' '}
              vs previous
            </>
          )}
        </p>

        {/* Proportional color strip */}
        <div className="flex h-12 rounded-xl overflow-hidden gap-0.5 bg-paper p-0.5 border border-line/60">
          {groups.map((g: any, i: number) => {
            const cat = g.category || (currentLvl === 'cat' ? g.key : 'Uncategorized');
            const c = getCategoryColor(cat);
            const share = ((g.amount_minor / (total || 1)) * 100).toFixed(1);
            return (
              <button
                key={g.key}
                type="button"
                onClick={() => canDrill && pushDrill(currentLvl, g.key)}
                title={`${g.key}: ${share}% (${rp(g.amount_minor)})`}
                aria-label={`${g.key}: ${share}%`}
                style={{
                  flexGrow: Math.max(1, g.amount_minor),
                  backgroundColor: c,
                  opacity: shade(i),
                  backgroundImage:
                    'repeating-linear-gradient(135deg, rgba(255,255,255,0.14) 0 2px, transparent 2px 7px)',
                }}
                className="min-w-[4px] border-none p-0 transition-[flex-grow,filter] active:brightness-110"
              />
            );
          })}
        </div>
      </div>

      {/* Ranked List */}
      <ul className="list-none m-0 p-0 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
        {groups.map((g: any, i: number) => {
          const cat = g.category || (currentLvl === 'cat' ? g.key : 'Uncategorized');
          const c = getCategoryColor(cat);
          const share = total > 0 ? ((g.amount_minor / total) * 100).toFixed(1) : '0';
          const delta = g.delta_amount_minor;

          return (
            <li key={g.key} className="border-t border-line first:border-t-0">
              <button
                type="button"
                onClick={() => {
                  if (canDrill) {
                    pushDrill(currentLvl, g.key);
                  } else if (onSelectMerchant) {
                    onSelectMerchant(g.key);
                  }
                }}
                className="w-full text-left bg-transparent grid grid-cols-[12px_minmax(0,1fr)_auto_18px] gap-x-3 gap-y-0.5 items-center px-4 py-3 min-h-[64px] hover:bg-press/60 active:bg-press transition-colors"
              >
                {/* Dot */}
                <span
                  className="w-3 h-3 rounded-[4px]"
                  style={{ backgroundColor: c, opacity: shade(i) }}
                />

                {/* Name */}
                <span className="font-semibold text-ink truncate">{g.key}</span>

                {/* Amount */}
                <span className="font-semibold text-ink text-right">{rp(g.amount_minor)}</span>

                {/* Chevron */}
                {canDrill ? (
                  <ChevronRight className="w-4 h-4 text-ink-2 col-start-4 row-span-2" />
                ) : (
                  <span className="col-start-4 row-span-2" />
                )}

                {/* Meta bar & details */}
                <div className="col-start-2 col-end-4 flex items-center gap-2.5 text-[13px] text-ink-2">
                  <div className="flex-1 h-1.5 bg-paper rounded-full overflow-hidden">
                    <div
                      className="h-full rounded-full transition-all duration-300"
                      style={{
                        width: `${Math.min(100, Math.max(1, Number(share)))}%`,
                        backgroundColor: c,
                        opacity: shade(i),
                      }}
                    />
                  </div>
                  <span>{share}%</span>
                  {compare && delta != null && delta !== 0 && (
                    <span className={delta > 0 ? 'text-neg font-medium' : 'text-pos font-medium'}>
                      {delta > 0 ? '+' : '−'}
                      {rpShort(delta)}
                    </span>
                  )}
                  <span>{g.transaction_count}×</span>
                </div>
              </button>
            </li>
          );
        })}
      </ul>

      {/* Not Counted row card */}
      <div className="px-4 py-4">
        <button
          type="button"
          onClick={() => {
            haptic();
            setNotCountedSheetOpen(true);
          }}
          className="w-full flex items-center gap-3 p-3.5 border border-dashed border-line bg-sheet/40 hover:bg-sheet rounded-2xl text-left min-h-[64px] transition-colors active:bg-press"
        >
          <div className="flex-1">
            <strong className="block text-ink text-[15px] font-semibold">
              {rp(notCountedTotal)} not counted
            </strong>
            <span className="text-sm text-ink-2">
              Moved between your own accounts
              {excludedOneOffs > 0 && !includeOneOffs
                ? `, plus ${rpShort(excludedOneOffs)} in one-offs`
                : ''}
            </span>
          </div>
          <ChevronRight className="w-5 h-5 text-ink-2 shrink-0" />
        </button>
      </div>

      {/* Filter Options Bottom Sheet */}
      <BottomSheet
        isOpen={filterSheetOpen}
        onClose={() => setFilterSheetOpen(false)}
        title="Show spending for"
      >
        <h3 className="text-sm font-semibold text-ink-2 uppercase tracking-wide mt-3 mb-2">Month</h3>
        <MonthPicker
          value={selectedMonth}
          initialYear={Number(from.slice(0, 4))}
          onSelect={(ym) => {
            setSelectedPeriodKey(MONTH_KEY_PREFIX + ym);
            setFilterSheetOpen(false);
          }}
        />

        <h3 className="text-sm font-semibold text-ink-2 uppercase tracking-wide mt-5 mb-2">Period</h3>
        <div className="grid gap-2">
          {periods.map((p) => {
            const [pFrom, pTo] = p.getRange();
            const isSelected = selectedPeriodKey === p.key;
            return (
              <button
                key={p.key}
                type="button"
                onClick={() => {
                  haptic();
                  setSelectedPeriodKey(p.key);
                  setFilterSheetOpen(false);
                }}
                className={`flex items-center justify-between border rounded-xl px-3.5 py-3 min-h-[50px] font-medium text-left transition-colors ${
                  isSelected
                    ? 'border-ink bg-sheet shadow-sm text-ink font-semibold'
                    : 'border-line bg-paper text-ink hover:bg-sheet'
                }`}
              >
                <span>{p.label}</span>
                <span className="text-xs text-ink-2">
                  {fmtShort(pFrom)} – {fmtShort(pTo)}
                </span>
              </button>
            );
          })}
        </div>

        <h3 className="text-sm font-semibold text-ink-2 uppercase tracking-wide mt-5 mb-2">Group by</h3>
        <div className="grid grid-cols-3 gap-2">
          {Object.entries(LEVELS).map(([k, lab]) => {
            const isSelected = level === k;
            return (
              <button
                key={k}
                type="button"
                onClick={() => {
                  haptic();
                  setLevel(k as any);
                  setPath([]);
                  setFilterSheetOpen(false);
                }}
                className={`flex items-center justify-center border rounded-xl px-3 py-2.5 min-h-[46px] font-medium text-center text-sm transition-colors ${
                  isSelected
                    ? 'border-ink bg-sheet shadow-sm text-ink font-semibold'
                    : 'border-line bg-paper text-ink hover:bg-sheet'
                }`}
              >
                {lab}
              </button>
            );
          })}
        </div>

        <h3 className="text-sm font-semibold text-ink-2 uppercase tracking-wide mt-5 mb-2">Options</h3>
        <div className="space-y-3 divide-y divide-line/60">
          <label className="flex items-center justify-between py-2 cursor-pointer">
            <div>
              <span className="block text-ink font-medium">Compare with previous period</span>
              <small className="block text-ink-2 text-xs">Shows change for each group</small>
            </div>
            <input
              type="checkbox"
              checked={compare}
              onChange={(e) => {
                haptic();
                setCompare(e.target.checked);
              }}
              className="w-5 h-5 accent-ink rounded cursor-pointer"
            />
          </label>

          <label className="flex items-center justify-between pt-3 cursor-pointer">
            <div>
              <span className="block text-ink font-medium">Include one-offs</span>
              <small className="block text-ink-2 text-xs">Flights and big single payments</small>
            </div>
            <input
              type="checkbox"
              checked={includeOneOffs}
              onChange={(e) => {
                haptic();
                setIncludeOneOffs(e.target.checked);
              }}
              className="w-5 h-5 accent-ink rounded cursor-pointer"
            />
          </label>
        </div>
      </BottomSheet>

      {/* Not Counted Summary Bottom Sheet */}
      <BottomSheet
        isOpen={notCountedSheetOpen}
        onClose={() => setNotCountedSheetOpen(false)}
        title="Not counted as spending"
      >
        <p className="text-ink-2 text-sm mt-1 mb-4">
          Money that moved, but didn't leave you. It is left out of every spending total.
        </p>

        <ul className="list-none m-0 p-0 divide-y divide-line">
          {notCountedData?.items && notCountedData.items.length > 0 ? (
            notCountedData.items.map((item: any, i: number) => (
              <li key={i} className="flex justify-between items-center py-3 text-sm">
                <span className="text-ink font-medium">{item.title}</span>
                <span className="text-ink font-semibold">{rp(item.amount_minor)}</span>
              </li>
            ))
          ) : (
            <>
              {notCountedData?.internal_transfers > 0 && (
                <li className="flex justify-between items-center py-3 text-sm">
                  <span className="text-ink font-medium">Internal account transfers</span>
                  <span className="text-ink font-semibold">{rp(notCountedData.internal_transfers)}</span>
                </li>
              )}
              {notCountedData?.untracked_transfers > 0 && (
                <li className="flex justify-between items-center py-3 text-sm">
                  <span className="text-ink font-medium">Transfers to untracked accounts</span>
                  <span className="text-ink font-semibold">{rp(notCountedData.untracked_transfers)}</span>
                </li>
              )}
              {notCountedData?.cashback > 0 && (
                <li className="flex justify-between items-center py-3 text-sm">
                  <span className="text-ink font-medium">Cashback</span>
                  <span className="text-ink font-semibold">{rp(notCountedData.cashback)}</span>
                </li>
              )}
              {notCountedData?.interest > 0 && (
                <li className="flex justify-between items-center py-3 text-sm">
                  <span className="text-ink font-medium">Interest</span>
                  <span className="text-ink font-semibold">{rp(notCountedData.interest)}</span>
                </li>
              )}
              {notCountedData?.taxes > 0 && (
                <li className="flex justify-between items-center py-3 text-sm">
                  <span className="text-ink font-medium">Taxes</span>
                  <span className="text-ink font-semibold">{rp(notCountedData.taxes)}</span>
                </li>
              )}
            </>
          )}

          {excludedOneOffs > 0 && (
            <li className="flex justify-between items-center py-3 text-sm">
              <span className="text-ink font-medium">
                One-offs {includeOneOffs ? '(included now)' : '(hidden)'}
              </span>
              <span className="text-ink font-semibold">{rp(excludedOneOffs)}</span>
            </li>
          )}
        </ul>

        <p className="text-ink-2 text-xs mt-5">
          Transfers to Saqu and BCA stay here until those accounts are imported.
        </p>
      </BottomSheet>
    </section>
  );
};
