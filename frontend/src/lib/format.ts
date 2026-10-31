export function rp(minorUnits: number | null | undefined): string {
  if (minorUnits === null || minorUnits === undefined) return 'Rp0';
  const rupiah = Math.round(Math.abs(minorUnits) / 100);
  return 'Rp' + rupiah.toLocaleString('id-ID');
}

export function rpShort(minorUnits: number | null | undefined): string {
  if (minorUnits === null || minorUnits === undefined) return 'Rp0';
  const rupiah = Math.abs(minorUnits) / 100;
  if (rupiah >= 1e6) {
    return 'Rp' + (rupiah / 1e6).toLocaleString('id-ID', { maximumFractionDigits: 1 }) + ' jt';
  }
  return 'Rp' + Math.round(rupiah / 1000) + ' rb';
}

// Statements come from Indonesian banks, so their dates are read in WIB regardless of the viewer's timezone.
const STATEMENT_TZ = 'Asia/Jakarta';

const PLAIN_DATE = /^\d{4}-\d{2}-\d{2}$/;

// Formats a date the way the statement means it. A plain "YYYY-MM-DD" is a calendar day with no
// time of day, so it is shown as is; a timestamp is shown as the day it falls on in WIB (the API
// sends instants in UTC, where a statement day starting at midnight WIB would still be the
// previous day). Neither depends on the viewer's timezone. A Date object is formatted as given.
function formatStatementDate(dateStrOrObj: string | Date, options: Intl.DateTimeFormatOptions): string {
  if (typeof dateStrOrObj !== 'string') return dateStrOrObj.toLocaleDateString('en-GB', options);
  if (PLAIN_DATE.test(dateStrOrObj)) {
    return new Date(dateStrOrObj).toLocaleDateString('en-GB', { ...options, timeZone: 'UTC' });
  }
  return new Date(dateStrOrObj).toLocaleDateString('en-GB', { ...options, timeZone: STATEMENT_TZ });
}

// The statement day (YYYY-MM-DD, in WIB) a timestamp falls on; used to group transactions by day.
export function statementDay(iso: string): string {
  return new Intl.DateTimeFormat('en-CA', {
    timeZone: STATEMENT_TZ,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(new Date(iso));
}

export function fmtLong(dateStrOrObj: string | Date | null | undefined): string {
  if (!dateStrOrObj) return '';
  return formatStatementDate(dateStrOrObj, { day: 'numeric', month: 'short', year: 'numeric' });
}

export function fmtShort(dateStrOrObj: string | Date | null | undefined): string {
  if (!dateStrOrObj) return '';
  return formatStatementDate(dateStrOrObj, { day: 'numeric', month: 'short' });
}

export function fmtWeekday(dateStrOrObj: string | Date | null | undefined): string {
  if (!dateStrOrObj) return '';
  return formatStatementDate(dateStrOrObj, { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' });
}

function statementDateParts(dateStr: string) {
  const parts = new Intl.DateTimeFormat('en-GB', {
    timeZone: STATEMENT_TZ,
    day: 'numeric',
    month: 'short',
    year: 'numeric',
  }).formatToParts(new Date(dateStr));
  const get = (type: string) => parts.find((p) => p.type === type)?.value ?? '';
  return { day: get('day'), month: get('month'), year: get('year') };
}

// Formats a statement period compactly: "1–31 Aug 2026", "1 Aug – 30 Sep 2026", "1 Dec 2025 – 31 Jan 2026".
export function fmtPeriod(start: string | null | undefined, end: string | null | undefined): string {
  if (!start || !end) return '';
  const s = statementDateParts(start);
  const e = statementDateParts(end);
  if (s.year !== e.year) {
    return `${s.day} ${s.month} ${s.year} – ${e.day} ${e.month} ${e.year}`;
  }
  if (s.month !== e.month) {
    return `${s.day} ${s.month} – ${e.day} ${e.month} ${e.year}`;
  }
  if (s.day !== e.day) {
    return `${s.day}–${e.day} ${e.month} ${e.year}`;
  }
  return `${e.day} ${e.month} ${e.year}`;
}

export function haptic(): void {
  try {
    if (typeof navigator !== 'undefined' && navigator.vibrate) {
      navigator.vibrate(8);
    }
  } catch {
    // Ignore if not supported
  }
}

export interface BankInfo {
  name: string;
  short: string;
  colorClass: string;
}

export function getBankInfo(accountName?: string | null): BankInfo {
  if (!accountName) {
    return { name: 'Account', short: 'Bank', colorClass: 'bg-paper text-ink-2 border-line' };
  }
  const lower = accountName.toLowerCase();
  if (lower.includes('blu')) {
    return { name: 'Blu (BCA Digital)', short: 'Blu', colorClass: 'bg-[#00838F]/15 text-[#006978] border-[#00838F]/30' };
  }
  if (lower.includes('jago')) {
    return { name: 'Bank Jago', short: 'Jago', colorClass: 'bg-[#B4772A]/15 text-[#8D5815] border-[#B4772A]/30' };
  }
  if (lower.includes('seabank')) {
    return { name: 'SeaBank', short: 'SeaBank', colorClass: 'bg-[#D84315]/15 text-[#BF360C] border-[#D84315]/30' };
  }
  if (lower.includes('gopay')) {
    return { name: 'GoPay', short: 'GoPay', colorClass: 'bg-[#2E7D32]/15 text-[#1B5E20] border-[#2E7D32]/30' };
  }
  if (lower.includes('saqu')) {
    return { name: 'Bank Saqu', short: 'Saqu', colorClass: 'bg-[#6A1B9A]/15 text-[#4A148C] border-[#6A1B9A]/30' };
  }
  if (lower.includes('bca')) {
    return { name: 'BCA', short: 'BCA', colorClass: 'bg-[#1565C0]/15 text-[#0D47A1] border-[#1565C0]/30' };
  }
  return { name: accountName, short: accountName.split(' ')[0], colorClass: 'bg-paper text-ink-2 border-line' };
}

