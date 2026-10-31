import React, { useState, useEffect, useMemo, useRef } from 'react';
import { Search, ChevronDown } from 'lucide-react';
import { apiClient } from '../../api/client';
import { BottomSheet } from '../../components/BottomSheet';
import { MonthPicker } from '../../components/MonthPicker';
import { useToast } from '../../components/Toast';
import { rp, fmtLong, fmtWeekday, haptic, getBankInfo, statementDay } from '../../lib/format';
import { getCategoryColor, getPeriods, resolvePeriod, wholeMonthOf, MONTH_KEY_PREFIX } from '../../lib/constants';

interface TransactionsViewProps {
  initialSearch?: string;
  onClearInitialSearch?: () => void;
}

interface CategoryItem {
  id: number;
  name: string;
  color?: string;
}

interface AccountItem {
  id: number;
  name: string;
  provider: string;
}

const KINDS = [
  { key: 'spend', label: 'Spending' },
  { key: 'review', label: 'Needs review' },
  { key: '', label: 'All' },
  { key: 'internal', label: 'Between my accounts' },
  { key: 'income', label: 'Money in' },
  { key: 'oneoff', label: 'One-offs' },
];

interface ToggleRowProps {
  checked: boolean;
  onChange: (next: boolean) => void;
  title: string;
  description: React.ReactNode;
}

// A whole-row switch: the 44px-tall row is the tap target, the switch shows the state, and
// the description spells out what the current state does.
const ToggleRow: React.FC<ToggleRowProps> = ({ checked, onChange, title, description }) => (
  <button
    type="button"
    role="switch"
    aria-checked={checked}
    onClick={() => {
      haptic();
      onChange(!checked);
    }}
    className={`w-full text-left flex items-start gap-3 rounded-xl border px-3.5 py-3 min-h-[60px] transition-colors ${
      checked ? 'border-ink bg-sheet ring-1 ring-ink' : 'border-line bg-paper hover:bg-sheet'
    }`}
  >
    <span className="flex-1 min-w-0">
      <span className="block text-ink font-semibold text-[15px]">{title}</span>
      <span className="block text-ink-2 text-[13px] leading-snug mt-0.5">{description}</span>
    </span>
    <span
      aria-hidden="true"
      className={`relative shrink-0 mt-0.5 w-[52px] h-8 rounded-full transition-colors ${
        checked ? 'bg-ink' : 'bg-line'
      }`}
    >
      <span
        className={`absolute top-1 left-1 w-6 h-6 rounded-full bg-sheet shadow transition-transform ${
          checked ? 'translate-x-5' : 'translate-x-0'
        }`}
      />
    </span>
  </button>
);

export const TransactionsView: React.FC<TransactionsViewProps> = ({
  initialSearch = '',
  onClearInitialSearch,
}) => {
  const { showToast } = useToast();
  const periods = getPeriods();
  const [selectedPeriodKey, setSelectedPeriodKey] = useState<string>('sept2026');
  const [searchQuery, setSearchQuery] = useState<string>(initialSearch);
  const [selectedKind, setSelectedKind] = useState<string>('spend');
  const [selectedAccount, setSelectedAccount] = useState<string>('');

  // Sheets
  const [periodSheetOpen, setPeriodSheetOpen] = useState<boolean>(false);
  const [activeTx, setActiveTx] = useState<any | null>(null);

  // Edit tx state inside sheet
  const [chosenCatId, setChosenCatId] = useState<number | null>(null);
  const [chosenOneOff, setChosenOneOff] = useState<boolean>(false);
  const [saveAsRule, setSaveAsRule] = useState<boolean>(true);
  // Whether an outgoing payment counts as spending or is set aside (moved to an account or
  // wallet the app can't see, e.g. an OVO top-up).
  const [chosenKind, setChosenKind] = useState<'spend' | 'untracked_transfer'>('spend');
  const [saving, setSaving] = useState<boolean>(false);

  // Uncategorized spending across all statements, shown on the Needs review chip
  const [reviewCount, setReviewCount] = useState<number | null>(null);
  const isReview = selectedKind === 'review';

  // Categories & Accounts list from server
  const [categories, setCategories] = useState<CategoryItem[]>([]);
  const [accounts, setAccounts] = useState<AccountItem[]>([]);

  // Sync initialSearch if prop changes
  useEffect(() => {
    if (initialSearch) {
      setSearchQuery(initialSearch);
      // Switch to All kinds and all time so a merchant or income source opened from
      // Summary or Breakdown shows every matching transaction, whatever period it was in.
      setSelectedKind('');
      setSelectedPeriodKey('all');
    }
  }, [initialSearch]);

  const currentPeriod = resolvePeriod(selectedPeriodKey, periods);
  const [from, to] = currentPeriod.getRange();
  const selectedMonth = wholeMonthOf(from, to);

  // Transactions list
  const [transactions, setTransactions] = useState<any[]>([]);
  const [loading, setLoading] = useState<boolean>(true);
  // Incremented per load so a slower, older response cannot overwrite a newer one
  const loadSeq = useRef(0);

  // Wait for typing to pause before searching
  const [debouncedSearch, setDebouncedSearch] = useState<string>(searchQuery);
  useEffect(() => {
    const timer = setTimeout(() => setDebouncedSearch(searchQuery), 250);
    return () => clearTimeout(timer);
  }, [searchQuery]);

  const refreshReviewCount = async () => {
    // Follow every page: a single page is capped at 500 rows.
    let count = 0;
    let cursor: string | undefined;
    do {
      const res = await apiClient.GET('/api/transactions', {
        params: { query: cursor ? { kind: 'review', limit: 500, cursor } : { kind: 'review', limit: 500 } },
      });
      if (!res.data) return;
      count += res.data.items?.length ?? 0;
      cursor = res.data.has_more ? res.data.next_cursor || undefined : undefined;
    } while (cursor);
    setReviewCount(count);
  };

  // Load categories, accounts and the review count
  useEffect(() => {
    refreshReviewCount();

    apiClient.GET('/api/categories').then((res) => {
      if (Array.isArray(res.data)) {
        setCategories(res.data);
      }
    });

    apiClient.GET('/api/accounts').then((res) => {
      if (Array.isArray(res.data)) {
        setAccounts(res.data);
      }
    });
  }, []);

  // Fetch transactions
  const loadTransactions = async () => {
    const seq = ++loadSeq.current;
    setLoading(true);
    try {
      // Needs review covers every statement so nothing is missed by the period picker.
      const queryParams: any = isReview ? { limit: 500 } : { from, to, limit: 500 };
      if (selectedKind && selectedKind !== 'oneoff') {
        queryParams.kind = selectedKind;
      }
      if (debouncedSearch.trim()) {
        queryParams.q = debouncedSearch.trim();
      }
      if (selectedAccount.trim()) {
        queryParams.account = selectedAccount.trim();
      }

      // Follow the cursor until every page of the period is loaded
      let rows: any[] = [];
      let cursor: string | undefined;
      do {
        const res = await apiClient.GET('/api/transactions', {
          params: { query: cursor ? { ...queryParams, cursor } : queryParams },
        });
        if (seq !== loadSeq.current) return;
        if (res.error || !res.data) {
          showToast(`Failed to load transactions: ${res.error?.message || 'Error'}`);
          return;
        }
        rows = rows.concat(res.data.items || []);
        cursor = res.data.has_more ? res.data.next_cursor || undefined : undefined;
      } while (cursor);

      if (selectedKind === 'oneoff') {
        rows = rows.filter((t: any) => t.enrichment?.is_one_off);
      }
      setTransactions(rows);
      if (isReview && !debouncedSearch.trim() && !selectedAccount.trim()) {
        setReviewCount(rows.length);
      }
    } catch (err) {
      console.error('Failed to load transactions', err);
      if (seq === loadSeq.current) showToast('Failed to load transactions.');
    } finally {
      if (seq === loadSeq.current) setLoading(false);
    }
  };

  useEffect(() => {
    loadTransactions();
  }, [from, to, selectedKind, selectedAccount, debouncedSearch]);

  // Group by date
  const groupedDays = useMemo(() => {
    const map = new Map<string, any[]>();
    for (const t of transactions) {
      const d = t.posted_at ? statementDay(t.posted_at) : 'Unknown';
      if (!map.has(d)) map.set(d, []);
      map.get(d)!.push(t);
    }
    return Array.from(map.entries());
  }, [transactions]);

  const openTransactionDetail = (t: any) => {
    haptic();
    setActiveTx(t);
    const existingCat = categories.find((c) => c.name === t.enrichment?.category_name);
    setChosenCatId(existingCat ? existingCat.id : null);
    setChosenOneOff(!!t.enrichment?.is_one_off);
    setChosenKind(t.enrichment?.kind === 'untracked_transfer' ? 'untracked_transfer' : 'spend');
    // Off by default: a rule changes past and future transactions, so it is opt-in.
    setSaveAsRule(false);
  };

  const handleSaveTransaction = async () => {
    if (!activeTx) return;
    const originalKind = activeTx.enrichment?.kind || 'spend';
    const kindChanged =
      activeTx.amount_minor < 0 &&
      (originalKind === 'spend' || originalKind === 'untracked_transfer') &&
      chosenKind !== originalKind;
    const setAside = kindChanged && chosenKind === 'untracked_transfer';
    setSaving(true);
    try {
      const res = await apiClient.PATCH('/api/transactions/{id}', {
        params: { path: { id: activeTx.id } },
        body: {
          // A set-aside payment has no category; leave whatever it had alone.
          ...(setAside ? {} : { category_id: chosenCatId }),
          is_one_off: chosenOneOff,
          save_rule: saveAsRule,
          ...(kindChanged ? { kind: chosenKind } : {}),
        },
      });
      if (res.error) {
        showToast(`Failed to update: ${res.error.message || 'Error'}`);
        return;
      }

      setActiveTx(null);
      await Promise.all([loadTransactions(), refreshReviewCount()]);

      const catName = categories.find((c) => c.id === chosenCatId)?.name || 'Category';
      const pattern = activeTx.rule_pattern ? `“${activeTx.rule_pattern}”` : 'matching';
      if (saveAsRule && kindChanged) {
        showToast(
          setAside
            ? `Rule saved. Transactions containing ${pattern} are set aside.`
            : `Rule saved. Transactions containing ${pattern} now count as spending.`
        );
      } else if (saveAsRule) {
        showToast(`Rule saved. Transactions containing ${pattern} moved to ${catName}.`);
      } else {
        showToast('Transaction updated.');
      }
    } catch (err) {
      console.error('Failed to update transaction', err);
      showToast('Error updating transaction.');
    } finally {
      setSaving(false);
    }
  };

  return (
    <section className="page animate-in fade-in duration-150">
      {/* Top Header */}
      <header className="sticky top-0 z-30 bg-paper pt-[calc(10px+var(--safe-t))] px-4 pb-2.5 flex items-center justify-between min-h-[56px]">
        <h1 className="font-display font-bold text-2xl tracking-tight m-0 text-ink">Transactions</h1>
        {isReview ? (
          <span className="text-ink-2 font-semibold text-[15px] px-1">All statements</span>
        ) : (
        <button
          type="button"
          onClick={() => {
            haptic();
            setPeriodSheetOpen(true);
          }}
          className="border border-line bg-sheet rounded-full px-3.5 py-2 font-semibold text-[15px] inline-flex items-center gap-1.5 min-h-[40px] hover:bg-press active:bg-press transition-colors shadow-sm"
        >
          <span>{currentPeriod.label}</span>
          <ChevronDown className="w-4 h-4 text-ink-2" />
        </button>
        )}
      </header>

      {/* Sticky Search & Chips */}
      <div className="sticky top-[calc(56px+var(--safe-t))] z-20 bg-paper px-4 pb-2.5 space-y-2">
        <label className="flex items-center gap-2 bg-sheet border border-line rounded-xl px-3 min-h-[44px] shadow-sm">
          <Search className="w-4 h-4 text-ink-2 shrink-0" />
          <input
            type="search"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            placeholder="Search merchant, description, or bank"
            className="w-full bg-transparent border-none text-[15px] outline-none text-ink placeholder:text-ink-2 py-2"
          />
          {searchQuery && (
            <button
              type="button"
              onClick={() => {
                setSearchQuery('');
                if (onClearInitialSearch) onClearInitialSearch();
              }}
              className="text-xs text-ink-2 hover:text-ink px-1"
            >
              Clear
            </button>
          )}
        </label>

        {/* Bank & Account Filter Chips */}
        <div className="flex gap-1.5 overflow-x-auto pb-0.5 no-scrollbar -mx-4 px-4 items-center">
          <button
            type="button"
            onClick={() => {
              haptic();
              setSelectedAccount('');
            }}
            className={`px-3 py-1 rounded-lg text-xs font-semibold whitespace-nowrap transition-colors border ${
              selectedAccount === ''
                ? 'bg-ink text-sheet border-ink shadow-sm'
                : 'bg-sheet text-ink-2 border-line hover:text-ink'
            }`}
          >
            All Banks
          </button>
          {accounts.map((a) => {
            const isSelected = selectedAccount === a.provider || selectedAccount === a.name;
            const bank = getBankInfo(a.name);
            return (
              <button
                key={a.id}
                type="button"
                onClick={() => {
                  haptic();
                  setSelectedAccount(isSelected ? '' : a.provider);
                }}
                className={`px-2.5 py-1 rounded-lg text-xs font-semibold whitespace-nowrap transition-colors border flex items-center gap-1.5 ${
                  isSelected
                    ? 'bg-ink text-sheet border-ink shadow-sm'
                    : `bg-sheet text-ink border-line hover:bg-press`
                }`}
              >
                <span className={`w-2 h-2 rounded-full ${isSelected ? 'bg-sheet' : bank.colorClass.split(' ')[0]}`} />
                <span>{bank.short}</span>
              </button>
            );
          })}
        </div>

        {/* Kind filter chips */}
        <div className="flex gap-2 overflow-x-auto pb-0.5 no-scrollbar -mx-4 px-4">
          {KINDS.map((k) => {
            const isSelected = selectedKind === k.key;
            return (
              <button
                key={k.key}
                type="button"
                onClick={() => {
                  haptic();
                  setSelectedKind(k.key);
                }}
                className={`border rounded-full px-3.5 py-1.5 font-medium text-sm whitespace-nowrap min-h-[36px] transition-colors ${
                  isSelected
                    ? 'bg-ink text-sheet border-ink shadow-sm'
                    : 'bg-sheet text-ink border-line hover:bg-press'
                }`}
              >
                {k.label}
                {k.key === 'review' && reviewCount !== null && reviewCount > 0 && (
                  <span
                    className={`ml-1.5 inline-flex items-center justify-center min-w-[20px] h-5 px-1.5 rounded-full text-xs font-semibold ${
                      isSelected ? 'bg-sheet text-ink' : 'bg-neg/10 text-neg'
                    }`}
                  >
                    {reviewCount}
                  </span>
                )}
              </button>
            );
          })}
        </div>
      </div>

      {/* Transactions List */}
      <div className="mt-1">
        {loading && transactions.length === 0 ? (
          <div className="py-16 text-center text-ink-2">Loading transactions...</div>
        ) : transactions.length === 0 ? (
          <div className="py-16 px-6 text-center">
            {isReview && !searchQuery ? (
              <>
                <p className="font-semibold text-ink text-base mb-1">Nothing to review</p>
                <p className="text-ink-2 text-sm">Every spending transaction has a category.</p>
              </>
            ) : (
              <>
                <p className="font-semibold text-ink text-base mb-1">No transactions match</p>
                <p className="text-ink-2 text-sm">Try another bank or type above, or clear the search.</p>
              </>
            )}
          </div>
        ) : (
          groupedDays.map(([day, items]) => {
            const daySpent = items
              .filter((t) => t.enrichment?.kind === 'spend')
              .reduce((s, t) => s + Math.abs(t.amount_minor), 0);

            return (
              <div key={day} className="mb-2">
                {/* Day Header */}
                <div className="sticky top-[calc(56px+132px+var(--safe-t))] z-10 flex justify-between px-4 py-2 bg-paper/95 backdrop-blur-sm text-[13px] font-semibold text-ink-2">
                  <span>{fmtWeekday(day)}</span>
                  <span>{daySpent > 0 ? `−${rp(daySpent)}` : ''}</span>
                </div>

                {/* Day rows */}
                <ul className="list-none m-0 p-0 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
                  {items.map((t) => {
                    const isExpense = t.amount_minor < 0;
                    const kind = t.enrichment?.kind || 'spend';
                    const isExcluded = kind !== 'spend';
                    const title =
                      t.enrichment?.merchant_name ||
                      t.counterparty_name ||
                      t.payment_hint ||
                      t.display_name ||
                      t.raw_description ||
                      'Transaction';
                    const catName = t.enrichment?.category_name;
                    const c = getCategoryColor(catName);
                    const bank = getBankInfo(t.account_name);

                    return (
                      <li key={t.id} className="border-t border-line first:border-t-0">
                        <button
                          type="button"
                          onClick={() => openTransactionDetail(t)}
                          className={`w-full text-left bg-transparent grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-1 px-4 py-3 min-h-[64px] items-center hover:bg-press/60 active:bg-press transition-colors ${
                            isExcluded ? 'opacity-70' : ''
                          }`}
                        >
                          {/* Title */}
                          <span className={`font-semibold truncate ${isExcluded ? 'text-ink-2' : 'text-ink'}`}>
                            {title}
                          </span>

                          {/* Amount */}
                          <span
                            className={`font-semibold text-right ${
                              !isExpense ? 'text-pos' : isExcluded ? 'text-ink-2' : 'text-ink'
                            }`}
                          >
                            {!isExpense ? '+' : '−'}
                            {rp(t.amount_minor)}
                          </span>

                          {/* Subline: Category / Kind tag + Clear Bank Info Badge */}
                          <div className="text-[13px] text-ink-2 flex items-center gap-2 min-w-0 flex-wrap">
                            {isExcluded ? (
                              <span className="font-medium text-ink-2">
                                {kind === 'internal_transfer'
                                  ? 'Between my accounts'
                                  : kind === 'income'
                                  ? 'Money in'
                                  : kind === 'untracked_transfer'
                                  ? 'Set aside'
                                  : kind === 'fee'
                                  ? 'Fee'
                                  : kind === 'refund'
                                  ? 'Refund'
                                  : 'Not counted'}
                              </span>
                            ) : (
                              <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
                                <span
                                  className="w-2 h-2 rounded-[3px] inline-block shrink-0"
                                  style={{ backgroundColor: c }}
                                />
                                <span className="font-medium text-ink">{catName || 'Uncategorized'}</span>
                                {t.enrichment?.platform_name && (
                                  <span>· {t.enrichment.platform_name}</span>
                                )}
                              </span>
                            )}

                            {/* Bank badge showing source bank and counterparty */}
                            <span
                              className={`inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[11px] font-semibold border ${bank.colorClass} shrink-0`}
                              title={`Source bank: ${t.account_name || 'Account'}`}
                            >
                              <span>{bank.short}</span>
                              {t.counterparty_bank && (
                                <>
                                  <span className="opacity-50">→</span>
                                  <span className="truncate max-w-[85px]">{t.counterparty_bank}</span>
                                </>
                              )}
                            </span>
                          </div>

                          {/* Full statement text so the transaction can be recognised */}
                          {isReview && (
                            <span className="col-span-2 text-xs text-ink-2 font-mono break-all line-clamp-2">
                              {t.raw_description}
                            </span>
                          )}

                          {/* One-off badge */}
                          {t.enrichment?.is_one_off && (
                            <span className="text-xs text-ink-2 text-right">One-off</span>
                          )}
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </div>
            );
          })
        )}
      </div>

      {/* Period Selection Bottom Sheet */}
      <BottomSheet
        isOpen={periodSheetOpen}
        onClose={() => setPeriodSheetOpen(false)}
        title="Show transactions for"
      >
        <h3 className="text-sm font-semibold text-ink-2 uppercase tracking-wide mt-3 mb-2">Month</h3>
        <MonthPicker
          value={selectedMonth}
          initialYear={selectedMonth ? Number(selectedMonth.slice(0, 4)) : new Date().getFullYear()}
          onSelect={(ym) => {
            setSelectedPeriodKey(MONTH_KEY_PREFIX + ym);
            setPeriodSheetOpen(false);
          }}
        />

        <h3 className="text-sm font-semibold text-ink-2 uppercase tracking-wide mt-5 mb-2">Period</h3>
        <div className="grid gap-2">
          {periods.map((p) => {
            const isSelected = selectedPeriodKey === p.key;
            return (
              <button
                key={p.key}
                type="button"
                onClick={() => {
                  haptic();
                  setSelectedPeriodKey(p.key);
                  setPeriodSheetOpen(false);
                }}
                className={`flex items-center justify-between border rounded-xl px-3.5 py-3 min-h-[50px] font-medium text-left transition-colors ${
                  isSelected
                    ? 'border-ink bg-sheet shadow-sm text-ink font-semibold'
                    : 'border-line bg-paper text-ink hover:bg-sheet'
                }`}
              >
                <span>{p.label}</span>
              </button>
            );
          })}
        </div>
      </BottomSheet>

      {/* Transaction Detail & Edit Bottom Sheet */}
      <BottomSheet
        isOpen={!!activeTx}
        onClose={() => setActiveTx(null)}
        title={
          activeTx?.enrichment?.merchant_name ||
          activeTx?.counterparty_name ||
          activeTx?.payment_hint ||
          activeTx?.display_name ||
          activeTx?.raw_description ||
          'Transaction'
        }
      >
        {activeTx && (() => {
          const bank = getBankInfo(activeTx.account_name);
          const originalKind = activeTx.enrichment?.kind || 'spend';
          // Outgoing payments that count as spending or are set aside can be flipped.
          const canToggleKind =
            activeTx.amount_minor < 0 && (originalKind === 'spend' || originalKind === 'untracked_transfer');
          const effectiveKind = canToggleKind ? chosenKind : originalKind;
          const kindChanged = canToggleKind && chosenKind !== originalKind;
          return (
            <div>
              {/* Big Amount */}
              <p
                className={`font-display text-3xl font-bold tracking-tight my-2 ${
                  activeTx.amount_minor > 0 ? 'text-pos' : 'text-ink'
                }`}
              >
                {activeTx.amount_minor > 0 ? '+' : '−'}
                {rp(activeTx.amount_minor)}
              </p>

              {/* Key-Value Details */}
              <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm my-3 border-y border-line py-3">
                <dt className="text-ink-2 font-medium">Date</dt>
                <dd className="m-0 text-ink">{fmtLong(activeTx.posted_at)}</dd>

                {/* Bank from which transaction originated */}
                <dt className="text-ink-2 font-medium">Bank / Source</dt>
                <dd className="m-0 text-ink flex items-center gap-2">
                  <span className="font-semibold">{activeTx.account_name || 'Account'}</span>
                  <span className={`px-2 py-0.5 rounded text-xs font-semibold border ${bank.colorClass}`}>
                    {bank.name}
                  </span>
                </dd>

                {activeTx.counterparty_bank && (
                  <>
                    <dt className="text-ink-2 font-medium">Destination Bank</dt>
                    <dd className="m-0 font-semibold text-ink flex items-center gap-1.5">
                      <span>{activeTx.counterparty_bank}</span>
                      {activeTx.counterparty_account && (
                        <span className="text-xs text-ink-2 font-mono">({activeTx.counterparty_account})</span>
                      )}
                    </dd>
                  </>
                )}

                {activeTx.counterparty_name && (
                  <>
                    <dt className="text-ink-2 font-medium">Counterparty</dt>
                    <dd className="m-0 text-ink">{activeTx.counterparty_name}</dd>
                  </>
                )}

                <dt className="text-ink-2 font-medium">Statement</dt>
                <dd className="m-0 text-ink break-words">{activeTx.raw_description}</dd>

                {activeTx.enrichment?.platform_name && (
                  <>
                    <dt className="text-ink-2 font-medium">Platform</dt>
                    <dd className="m-0 text-ink">{activeTx.enrichment.platform_name}</dd>
                  </>
                )}
              </dl>

              {canToggleKind && (
                <div className="mt-4">
                  <ToggleRow
                    checked={chosenKind === 'spend'}
                    onChange={(on) => setChosenKind(on ? 'spend' : 'untracked_transfer')}
                    title="Count as spending"
                    description={
                      chosenKind === 'spend'
                        ? 'Counted in your spending totals.'
                        : "Set aside: not counted. Use this for money moved to a wallet or account you don't import."
                    }
                  />
                </div>
              )}

              {effectiveKind !== 'spend' ? (
                <>
                <p className="text-ink-2 text-sm mt-4">
                  {kindChanged
                    ? "This will be set aside instead of counted as spending."
                    : originalKind === 'internal_transfer'
                    ? "This moved money between your own accounts, so it isn't counted as spending."
                    : originalKind === 'untracked_transfer'
                    ? "This moved your money to an account, e-wallet or currency you don't track, so it's set aside instead of counted as spending."
                    : originalKind === 'income'
                    ? "Money in isn't counted as spending."
                    : originalKind === 'refund'
                    ? "A refund or released card hold gives money back, so it isn't counted as income."
                    : "This isn't counted as spending."}
                </p>
                {kindChanged && (
                  <div className="mt-4">
                    <ToggleRow
                      checked={saveAsRule}
                      onChange={setSaveAsRule}
                      title="Use this for matching transactions"
                      description={
                        saveAsRule
                          ? activeTx.rule_pattern
                            ? <>Every transaction containing “<strong className="text-ink">{activeTx.rule_pattern}</strong>” is set aside, past and future.</>
                            : 'Saves a rule that sets matching transactions aside, past and future.'
                          : 'Off: only this transaction changes.'
                      }
                    />
                    <div className="mt-6 pt-2 sticky bottom-0 bg-sheet pb-[calc(4px+var(--safe-b))]">
                      <button
                        type="button"
                        disabled={saving}
                        onClick={handleSaveTransaction}
                        className="w-full min-h-[50px] rounded-xl bg-ink text-sheet font-semibold text-base hover:opacity-90 active:opacity-80 transition-opacity disabled:opacity-50"
                      >
                        {saving ? 'Saving...' : saveAsRule ? 'Save and apply to matching' : 'Save'}
                      </button>
                    </div>
                  </div>
                )}
                </>
              ) : (
                <div>
                  {/* Category Selection Grid */}
                  <h3 className="text-sm font-semibold text-ink-2 uppercase tracking-wide mt-4 mb-2">
                    Category
                  </h3>
                  <div className="grid grid-cols-2 gap-2">
                    {categories.map((cat) => {
                      const isSelected = chosenCatId === cat.id;
                      const c = getCategoryColor(cat.name);
                      return (
                        <button
                          key={cat.id}
                          type="button"
                          onClick={() => {
                            haptic();
                            setChosenCatId(cat.id);
                          }}
                          className={`flex items-center gap-2.5 border rounded-xl px-3 py-2.5 min-h-[46px] font-medium text-left text-sm transition-colors ${
                            isSelected
                              ? 'border-ink bg-sheet shadow-sm text-ink font-semibold ring-1 ring-ink'
                              : 'border-line bg-paper text-ink hover:bg-sheet'
                          }`}
                        >
                          <span
                            className="w-2.5 h-2.5 rounded-[3px] shrink-0"
                            style={{ backgroundColor: c }}
                          />
                          <span className="truncate">{cat.name}</span>
                        </button>
                      );
                    })}
                  </div>

                  {/* Options */}
                  <h3 className="text-sm font-semibold text-ink-2 uppercase tracking-wide mt-5 mb-2">
                    Options
                  </h3>
                  <div className="space-y-2.5">
                    <ToggleRow
                      checked={saveAsRule}
                      onChange={setSaveAsRule}
                      title="Use this for matching transactions"
                      description={
                        saveAsRule ? (
                          activeTx.rule_pattern ? (
                            <>
                              Every transaction containing “<strong className="text-ink">{activeTx.rule_pattern}</strong>”
                              {kindChanged ? ' counts as spending in this category' : ' moves to this category'}, past and future.
                            </>
                          ) : (
                            'Saves a rule that updates past and future transactions.'
                          )
                        ) : (
                          'Off: only this transaction changes.'
                        )
                      }
                    />
                    <ToggleRow
                      checked={chosenOneOff}
                      onChange={setChosenOneOff}
                      title="One-off"
                      description={
                        chosenOneOff
                          ? 'Hidden from Breakdown unless one-offs are included.'
                          : 'Off: counted in Breakdown as usual.'
                      }
                    />
                  </div>

                  {/* Save button */}
                  <div className="mt-6 pt-2 sticky bottom-0 bg-sheet pb-[calc(4px+var(--safe-b))]">
                    <button
                      type="button"
                      disabled={saving}
                      onClick={handleSaveTransaction}
                      className="w-full min-h-[50px] rounded-xl bg-ink text-sheet font-semibold text-base hover:opacity-90 active:opacity-80 transition-opacity disabled:opacity-50"
                    >
                      {saving ? 'Saving...' : saveAsRule ? 'Save and apply to matching' : 'Save'}
                    </button>
                  </div>
                </div>
              )}
            </div>
          );
        })()}
      </BottomSheet>
    </section>
  );
};
