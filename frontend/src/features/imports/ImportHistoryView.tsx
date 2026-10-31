import React, { useEffect, useState } from 'react';
import { ArrowDown, ArrowUp, ChevronLeft, Trash2 } from 'lucide-react';
import { apiClient } from '../../api/client';
import { fmtLong, fmtPeriod, haptic } from '../../lib/format';

const PAGE_SIZE = 50;

type PeriodSort = 'period_desc' | 'period_asc';

interface ImportHistoryViewProps {
  accounts: any[];
  /** Account to start on; null shows every account. */
  initialAccountId: number | null;
  /** Bumps whenever imports change elsewhere (delete, upload) so the table reloads. */
  dataVersion: number;
  onBack: () => void;
  onDelete: (item: any) => void;
}

// Full import history as a table, optionally for one account, sortable by statement period.
export const ImportHistoryView: React.FC<ImportHistoryViewProps> = ({
  accounts,
  initialAccountId,
  dataVersion,
  onBack,
  onDelete,
}) => {
  const [accountId, setAccountId] = useState<number>(initialAccountId ?? 0);
  const [sort, setSort] = useState<PeriodSort>('period_desc');
  const [items, setItems] = useState<any[]>([]);
  const [total, setTotal] = useState<number>(0);
  const [loading, setLoading] = useState<boolean>(true);
  const [loadingMore, setLoadingMore] = useState<boolean>(false);
  const [error, setError] = useState<string | null>(null);

  const fetchPage = (offset: number) =>
    apiClient.GET('/api/imports', {
      params: {
        query: {
          limit: PAGE_SIZE,
          offset,
          sort,
          ...(accountId ? { account_id: accountId } : {}),
        },
      },
    });

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    fetchPage(0)
      .then((res) => {
        if (cancelled) return;
        if (res.data) {
          setItems(res.data.items);
          setTotal(res.data.total);
        } else {
          setError('Could not load the history.');
        }
      })
      .catch((err) => {
        if (cancelled) return;
        console.error('Failed to load import history', err);
        setError('Could not load the history.');
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [accountId, sort, dataVersion]);

  const loadMore = async () => {
    setLoadingMore(true);
    try {
      const res = await fetchPage(items.length);
      if (res.data) {
        const next = res.data.items;
        // Keep each id once in case imports changed between pages.
        setItems((prev) => {
          const seen = new Set(prev.map((h) => h.id));
          return [...prev, ...next.filter((h) => !seen.has(h.id))];
        });
        setTotal(res.data.total);
      }
    } catch (err) {
      console.error('Failed to load more history', err);
      setError('Could not load more.');
    } finally {
      setLoadingMore(false);
    }
  };

  const accountLabel = (h: any) => h.account_name || h.provider || `Account ${h.account_id}`;
  const SortIcon = sort === 'period_desc' ? ArrowDown : ArrowUp;

  return (
    <>
      <header className="sticky top-0 z-30 bg-paper pt-[calc(10px+var(--safe-t))] px-2 pb-2.5 flex items-center gap-1 min-h-[56px]">
        <button
          type="button"
          onClick={() => {
            haptic();
            onBack();
          }}
          className="w-11 h-11 rounded-xl flex items-center justify-center text-ink hover:bg-press active:bg-press transition-colors"
          aria-label="Back to imports"
        >
          <ChevronLeft className="w-6 h-6 stroke-[2]" />
        </button>
        <h1 className="font-display font-bold text-2xl tracking-tight m-0 text-ink">Import history</h1>
      </header>

      <div className="px-4 mt-1 mb-3">
        <label className="block">
          <span className="sr-only">Account</span>
          <select
            value={accountId}
            onChange={(e) => setAccountId(Number(e.target.value))}
            className="w-full bg-sheet border border-line rounded-xl px-3.5 min-h-[48px] text-[16px] text-ink outline-none focus:border-ink"
          >
            <option value={0}>All accounts</option>
            {accounts.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name}
              </option>
            ))}
          </select>
        </label>
      </div>

      {error && <p className="px-4 text-sm text-neg mb-3">{error}</p>}

      <div className="bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
        <table className="w-full border-collapse text-left">
          <thead>
            <tr className="text-xs font-semibold uppercase tracking-wide text-ink-2 border-b border-line">
              <th scope="col" className="px-4 py-2.5 font-semibold" aria-sort={sort === 'period_desc' ? 'descending' : 'ascending'}>
                <button
                  type="button"
                  onClick={() => {
                    haptic();
                    setSort(sort === 'period_desc' ? 'period_asc' : 'period_desc');
                  }}
                  className="inline-flex items-center gap-1 min-h-[32px] uppercase tracking-wide font-semibold text-ink"
                  aria-label={`Statement period, sorted ${sort === 'period_desc' ? 'newest' : 'oldest'} first. Tap to reverse`}
                >
                  Statement period
                  <SortIcon className="w-3.5 h-3.5 stroke-[2.5]" />
                </button>
              </th>
              <th scope="col" className="px-2 py-2.5 font-semibold text-right">Rows</th>
              <th scope="col" className="px-2 py-2.5 font-semibold hidden sm:table-cell">Imported</th>
              <th scope="col" className="w-12 py-2.5">
                <span className="sr-only">Delete</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {loading ? (
              <tr>
                <td colSpan={4} className="p-6 text-center text-sm text-ink-2">Loading...</td>
              </tr>
            ) : items.length === 0 ? (
              <tr>
                <td colSpan={4} className="p-6 text-center text-sm text-ink-2">No statements imported yet.</td>
              </tr>
            ) : (
              items.map((h) => (
                <tr key={h.id} className="border-t border-line first:border-t-0 align-middle">
                  <td className="px-4 py-3 min-w-0">
                    <div className="text-sm font-semibold text-ink">
                      {h.period_start && h.period_end ? fmtPeriod(h.period_start, h.period_end) : 'Unknown period'}
                    </div>
                    <div className="text-[13px] text-ink-2 mt-0.5">
                      {accountId === 0 ? `${accountLabel(h)} · ` : ''}
                      <span className="sm:hidden">Imported {fmtLong(h.imported_at)}</span>
                    </div>
                  </td>
                  <td className="px-2 py-3 text-sm text-ink text-right tabular-nums">{h.total_rows || 0}</td>
                  <td className="px-2 py-3 text-sm text-ink-2 hidden sm:table-cell">{fmtLong(h.imported_at)}</td>
                  <td className="py-1 pr-2 text-right">
                    <button
                      type="button"
                      onClick={() => {
                        haptic();
                        onDelete(h);
                      }}
                      className="w-11 h-11 rounded-xl inline-flex items-center justify-center text-ink-2 hover:text-neg hover:bg-press active:bg-press transition-colors"
                      aria-label={`Delete statement for ${accountLabel(h)}`}
                    >
                      <Trash2 className="w-4 h-4 stroke-[2]" />
                    </button>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      {items.length < total && (
        <div className="px-4 mt-3 mb-8">
          <button
            type="button"
            disabled={loadingMore}
            onClick={() => {
              haptic();
              loadMore();
            }}
            className="w-full min-h-[48px] rounded-xl border border-line bg-sheet text-ink font-semibold text-sm hover:bg-press active:bg-press transition-colors disabled:opacity-50"
          >
            {loadingMore ? 'Loading...' : `Show more (${total - items.length} more)`}
          </button>
        </div>
      )}
    </>
  );
};
