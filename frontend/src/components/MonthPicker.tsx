import React, { useState } from 'react';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { haptic } from '../lib/format';

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const MIN_YEAR = 2020;

interface MonthPickerProps {
  /** Selected month as YYYY-MM, or null when the current period is not a single month. */
  value: string | null;
  /** Year shown first. */
  initialYear: number;
  onSelect: (month: string) => void;
}

// Year stepper plus a 12-month grid. Months after the current one are disabled.
export const MonthPicker: React.FC<MonthPickerProps> = ({ value, initialYear, onSelect }) => {
  const now = new Date();
  const thisYear = now.getFullYear();
  const thisMonth = now.getMonth(); // 0-based
  const [year, setYear] = useState<number>(Math.min(Math.max(initialYear, MIN_YEAR), thisYear));

  return (
    <div>
      <div className="flex items-center justify-between mb-2">
        <button
          type="button"
          disabled={year <= MIN_YEAR}
          onClick={() => {
            haptic();
            setYear(year - 1);
          }}
          className="w-11 h-11 rounded-xl flex items-center justify-center text-ink hover:bg-press active:bg-press transition-colors disabled:opacity-30"
          aria-label={`Show ${year - 1}`}
        >
          <ChevronLeft className="w-5 h-5 stroke-[2]" />
        </button>
        <span className="font-display font-bold text-lg text-ink">{year}</span>
        <button
          type="button"
          disabled={year >= thisYear}
          onClick={() => {
            haptic();
            setYear(year + 1);
          }}
          className="w-11 h-11 rounded-xl flex items-center justify-center text-ink hover:bg-press active:bg-press transition-colors disabled:opacity-30"
          aria-label={`Show ${year + 1}`}
        >
          <ChevronRight className="w-5 h-5 stroke-[2]" />
        </button>
      </div>

      <div className="grid grid-cols-4 gap-2">
        {MONTHS.map((label, i) => {
          const ym = `${year}-${String(i + 1).padStart(2, '0')}`;
          const future = year === thisYear && i > thisMonth;
          const selected = value === ym;
          return (
            <button
              key={ym}
              type="button"
              disabled={future}
              aria-pressed={selected}
              onClick={() => {
                haptic();
                onSelect(ym);
              }}
              className={`border rounded-xl min-h-[46px] font-medium text-sm transition-colors disabled:opacity-30 ${
                selected
                  ? 'border-ink bg-sheet shadow-sm text-ink font-semibold ring-1 ring-ink'
                  : 'border-line bg-paper text-ink hover:bg-sheet'
              }`}
            >
              {label}
            </button>
          );
        })}
      </div>
    </div>
  );
};
