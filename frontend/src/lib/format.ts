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

export function fmtLong(dateStrOrObj: string | Date | null | undefined): string {
  if (!dateStrOrObj) return '';
  const d = typeof dateStrOrObj === 'string' ? new Date(dateStrOrObj) : dateStrOrObj;
  return d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' });
}

export function fmtShort(dateStrOrObj: string | Date | null | undefined): string {
  if (!dateStrOrObj) return '';
  const d = typeof dateStrOrObj === 'string' ? new Date(dateStrOrObj) : dateStrOrObj;
  return d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short' });
}

export function fmtWeekday(dateStrOrObj: string | Date | null | undefined): string {
  if (!dateStrOrObj) return '';
  const d = typeof dateStrOrObj === 'string' ? new Date(dateStrOrObj) : dateStrOrObj;
  return d.toLocaleDateString('en-GB', { weekday: 'short', day: 'numeric', month: 'short' });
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

