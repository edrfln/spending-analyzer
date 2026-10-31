export const CATEGORY_COLORS: Record<string, string> = {
  'Food': 'var(--c-food)',
  'Groceries': 'var(--c-groc)',
  'Shopping': 'var(--c-shop)',
  'Transport & travel': 'var(--c-trans)',
  'Bills & utilities': 'var(--c-bills)',
  'Entertainment': 'var(--c-ent)',
  'Pets': 'var(--c-pets)',
  'Transfers to people': 'var(--c-people)',
  'PayLater': 'var(--c-paylater)',
  'Cash': 'var(--c-cash)',
};

export const DEFAULT_CATEGORY_COLOR = 'var(--c-ent)';

export function getCategoryColor(cat?: string | null): string {
  if (!cat) return DEFAULT_CATEGORY_COLOR;
  return CATEGORY_COLORS[cat] || DEFAULT_CATEGORY_COLOR;
}

export interface PeriodOption {
  key: string;
  label: string;
  getRange: () => [string, string]; // [YYYY-MM-DD, YYYY-MM-DD]
}

export function formatDateISO(date: Date): string {
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, '0');
  const d = String(date.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

// Generate sensible period presets based on anchor date (defaults to current date or October 2026 if in prototype era)
export function getPeriods(): PeriodOption[] {
  // Use today's date
  const now = new Date();
  const year = now.getFullYear();
  const month = now.getMonth();

  return [
    {
      key: 'month',
      label: 'This month',
      getRange: () => [
        formatDateISO(new Date(year, month, 1)),
        formatDateISO(now),
      ],
    },
    {
      key: 'last',
      label: 'Last month',
      getRange: () => [
        formatDateISO(new Date(year, month - 1, 1)),
        formatDateISO(new Date(year, month, 0)),
      ],
    },
    {
      key: 'q',
      label: 'Last 3 months',
      getRange: () => [
        formatDateISO(new Date(year, month - 2, 1)),
        formatDateISO(now),
      ],
    },
    {
      key: 'sept2026',
      label: 'September 2026',
      getRange: () => ['2026-09-01', '2026-09-30'],
    },
    {
      key: 'oct2026',
      label: 'October 2026',
      getRange: () => ['2026-10-01', '2026-10-31'],
    },
    {
      key: 'ytd',
      label: 'This year',
      getRange: () => [
        formatDateISO(new Date(year, 0, 1)),
        formatDateISO(now),
      ],
    },
    {
      key: 'all',
      label: 'All time',
      getRange: () => ['2000-01-01', formatDateISO(now)],
    },
  ];
}


const LONG_MONTHS = [
  'January', 'February', 'March', 'April', 'May', 'June',
  'July', 'August', 'September', 'October', 'November', 'December',
];

// Period key for one calendar month, e.g. "ym:2026-03".
export const MONTH_KEY_PREFIX = 'ym:';

// A whole calendar month (YYYY-MM) as a period, e.g. "March 2026".
export function monthPeriod(ym: string): PeriodOption {
  const [y, m] = ym.split('-').map(Number);
  return {
    key: MONTH_KEY_PREFIX + ym,
    label: `${LONG_MONTHS[m - 1]} ${y}`,
    getRange: () => [formatDateISO(new Date(y, m - 1, 1)), formatDateISO(new Date(y, m, 0))],
  };
}

// The calendar month (YYYY-MM) a range covers exactly, or null when it is not a whole month.
export function wholeMonthOf(from: string, to: string): string | null {
  const [y, m, d] = to.split('-').map(Number);
  const isMonthEnd = new Date(y, m, 0).getDate() === d;
  return from.endsWith('-01') && from.slice(0, 7) === to.slice(0, 7) && isMonthEnd ? from.slice(0, 7) : null;
}

// Resolves a period key (a preset's, or "ym:YYYY-MM" for a picked month) to its period.
export function resolvePeriod(key: string, presets: PeriodOption[]): PeriodOption {
  if (key.startsWith(MONTH_KEY_PREFIX)) return monthPeriod(key.slice(MONTH_KEY_PREFIX.length));
  return presets.find((p) => p.key === key) || presets[0];
}
