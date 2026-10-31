import React, { useState, useEffect, useRef } from 'react';
import { Upload, Trash2, AlertTriangle, ChevronRight } from 'lucide-react';
import { apiClient } from '../../api/client';
import { BottomSheet } from '../../components/BottomSheet';
import { useToast } from '../../components/Toast';
import { fmtLong, fmtPeriod, haptic } from '../../lib/format';

const IMPORTS_PAGE_SIZE = 50;

export const ImportsView: React.FC = () => {
  const { showToast } = useToast();
  const fileInputRef = useRef<HTMLInputElement>(null);

  const [accounts, setAccounts] = useState<any[]>([]);
  const [importHistory, setImportHistory] = useState<any[]>([]);
  const [importTotal, setImportTotal] = useState<number>(0);
  const [loadingMore, setLoadingMore] = useState<boolean>(false);
  const [uploading, setUploading] = useState<boolean>(false);

  // Delete state
  const [deleteTarget, setDeleteTarget] = useState<any | null>(null);
  const [confirmClearAll, setConfirmClearAll] = useState<boolean>(false);
  const [deleting, setDeleting] = useState<boolean>(false);

  // Password-protected statement waiting for its password
  const [lockedFile, setLockedFile] = useState<File | null>(null);
  const [statementPassword, setStatementPassword] = useState<string>('');
  const [passwordError, setPasswordError] = useState<string | null>(null);

  // Account number editor
  const [editAccount, setEditAccount] = useState<any | null>(null);
  const [accountNoInput, setAccountNoInput] = useState<string>('');
  const [savingAccountNo, setSavingAccountNo] = useState<boolean>(false);

  const openAccountEditor = (a: any) => {
    haptic();
    setEditAccount(a);
    setAccountNoInput(a.account_no || '');
  };

  const handleSaveAccountNo = async () => {
    if (!editAccount) return;
    haptic();
    setSavingAccountNo(true);
    try {
      const res = await apiClient.PATCH('/api/accounts/{id}', {
        params: { path: { id: editAccount.id } },
        body: { account_no: accountNoInput },
      });
      if (res.error) {
        showToast(res.error.message || 'Could not save the account number.');
        return;
      }
      showToast(
        res.data?.account_no
          ? `Saved. Transfers to ${res.data.account_no} now count as your own.`
          : 'Account number removed.'
      );
      setEditAccount(null);
      await loadData();
    } catch (err: any) {
      showToast(`Error: ${err.message || 'Failed to save'}`);
    } finally {
      setSavingAccountNo(false);
    }
  };

  const loadData = async () => {
    try {
      const [acctRes, impRes] = await Promise.all([
        apiClient.GET('/api/accounts'),
        apiClient.GET('/api/imports', { params: { query: { limit: IMPORTS_PAGE_SIZE, offset: 0 } } }),
      ]);

      if (Array.isArray(acctRes.data)) {
        setAccounts(acctRes.data);
      }
      if (impRes.data) {
        setImportHistory(impRes.data.items);
        setImportTotal(impRes.data.total);
      }
    } catch (err) {
      console.error('Failed to load accounts or imports', err);
    }
  };

  const loadMore = async () => {
    setLoadingMore(true);
    try {
      const res = await apiClient.GET('/api/imports', {
        params: { query: { limit: IMPORTS_PAGE_SIZE, offset: importHistory.length } },
      });
      if (res.data) {
        const next = res.data.items;
        // A page can overlap what is loaded if imports changed meanwhile; keep each id once.
        setImportHistory((prev) => {
          const seen = new Set(prev.map((h) => h.id));
          return [...prev, ...next.filter((h) => !seen.has(h.id))];
        });
        setImportTotal(res.data.total);
      }
    } catch (err: any) {
      console.error('Failed to load more imports', err);
      showToast(`Couldn't load more: ${err.message || 'Network error'}`);
    } finally {
      setLoadingMore(false);
    }
  };

  // Group loaded imports under the year their statement period ends, newest year first.
  const importYearGroups = (() => {
    const byYear = new Map<string, any[]>();
    for (const h of importHistory) {
      const year = (h.period_end || h.imported_at || '').slice(0, 4) || 'Other';
      if (!byYear.has(year)) byYear.set(year, []);
      byYear.get(year)!.push(h);
    }
    return [...byYear.entries()]
      .sort(([a], [b]) => b.localeCompare(a))
      .map(([year, items]) => ({
        year,
        items: [...items].sort((x, y) => (y.period_end || '').localeCompare(x.period_end || '')),
      }));
  })();

  useEffect(() => {
    loadData();
  }, []);

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    haptic();
    await uploadStatement(file);
  };

  const handlePasswordSubmit = async () => {
    if (!lockedFile || !statementPassword) return;
    haptic();
    await uploadStatement(lockedFile, statementPassword);
  };

  // Uploads a statement; a password-protected PDF opens the password sheet and is retried
  // from there. The password lives only in this sheet's state and is sent once.
  const uploadStatement = async (file: File, password?: string) => {
    setUploading(true);

    try {
      const formData = new FormData();
      formData.append('file', file);
      if (password) {
        formData.append('password', password);
      }

      const res = await fetch('/api/imports', {
        method: 'POST',
        body: formData,
      });

      const data = await res.json();

      if (res.status === 422 && data?.error === 'password_required') {
        setLockedFile(file);
        setStatementPassword('');
        setPasswordError(password ? data.message || 'That password did not open the statement.' : null);
        return;
      }
      setLockedFile(null);
      setStatementPassword('');
      setPasswordError(null);

      if (!res.ok) {
        const errMsg = data?.message || data?.error || 'Import failed.';
        showToast(`Import failed: ${errMsg}`);
      } else if (res.status === 200 || data.duplicate) {
        // 200 = this exact file was imported before (201 = newly imported).
        const period = fmtPeriod(data.period_start, data.period_end);
        showToast(
          period
            ? `${file.name} (${period}) was already imported. Nothing changed.`
            : `${file.name} was already imported. Nothing changed.`
        );
      } else {
        const rows = data.total_rows ?? data.rows_inserted ?? 0;
        const period = fmtPeriod(data.period_start, data.period_end);
        const account = data.account_name || data.provider || file.name;
        showToast(
          period
            ? `Imported ${rows} rows from ${account}, ${period}. Balance check passed.`
            : `Imported ${rows} rows from ${file.name}. Balance check passed.`
        );
      }

      await loadData();
    } catch (err: any) {
      console.error('File upload failed', err);
      showToast(`Upload error: ${err.message || 'Network error'}`);
    } finally {
      setUploading(false);
      if (fileInputRef.current) {
        fileInputRef.current.value = '';
      }
    }
  };

  const handleDeleteSingle = async () => {
    if (!deleteTarget) return;
    haptic();
    setDeleting(true);

    try {
      const res = await apiClient.DELETE('/api/imports/{id}', {
        params: { path: { id: deleteTarget.id } },
      });

      if (res.error) {
        showToast(`Failed to delete: ${res.error.message || 'Error'}`);
      } else {
        showToast(`Deleted statement and ${res.data?.deleted_transactions_count ?? 0} transactions.`);
        setDeleteTarget(null);
        await loadData();
      }
    } catch (err: any) {
      console.error('Delete error', err);
      showToast(`Error: ${err.message || 'Failed to delete'}`);
    } finally {
      setDeleting(false);
    }
  };

  const handleDeleteAll = async () => {
    haptic();
    setDeleting(true);

    try {
      const res = await apiClient.DELETE('/api/imports');

      if (res.error) {
        showToast(`Failed to clear: ${res.error.message || 'Error'}`);
      } else {
        showToast(`Cleared all ${res.data?.deleted_imports_count ?? 0} statements.`);
        setConfirmClearAll(false);
        await loadData();
      }
    } catch (err: any) {
      console.error('Clear all error', err);
      showToast(`Error: ${err.message || 'Failed to clear data'}`);
    } finally {
      setDeleting(false);
    }
  };

  return (
    <section className="page animate-in fade-in duration-150">
      <header className="sticky top-0 z-30 bg-paper pt-[calc(10px+var(--safe-t))] px-4 pb-2.5 flex items-center min-h-[56px]">
        <h1 className="font-display font-bold text-2xl tracking-tight m-0 text-ink">Imports</h1>
      </header>

      {/* Upload button & dropzone */}
      <div className="px-4 mt-2">
        <label
          htmlFor="file-upload"
          className={`flex items-center justify-center gap-2.5 w-full min-h-[56px] rounded-2xl bg-ink text-sheet font-semibold text-[17px] shadow-sm cursor-pointer hover:opacity-90 active:opacity-85 transition-opacity ${
            uploading ? 'opacity-60 cursor-not-allowed' : ''
          }`}
        >
          <Upload className="w-5 h-5 stroke-[2.2]" />
          <span>{uploading ? 'Ingesting statement...' : 'Add a statement'}</span>
        </label>
        <input
          ref={fileInputRef}
          id="file-upload"
          type="file"
          accept=".csv,.pdf,text/csv,application/pdf"
          disabled={uploading}
          onChange={handleFileChange}
          className="sr-only"
        />
        <p className="text-center text-ink-2 text-sm mt-2 mb-6">
          Blu CSV, or a Jago, SeaBank or Bank Saqu PDF. Opens Files on mobile.
        </p>
      </div>

      {/* Accounts List */}
      <h2 className="font-display font-bold text-lg text-ink px-4 mt-6 mb-2">Accounts</h2>
      <ul className="list-none m-0 p-0 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
        {accounts.map((a) => {
          const isTracked = !!a.tracked;
          return (
            <li key={a.id || a.key || a.name} className="border-t border-line first:border-t-0">
              <button
                type="button"
                onClick={() => openAccountEditor(a)}
                className="w-full text-left bg-transparent p-3.5 px-4 grid grid-cols-[minmax(0,1fr)_auto_16px] gap-x-3 gap-y-0.5 items-center min-h-[60px] hover:bg-press/60 active:bg-press transition-colors"
                aria-label={`${a.name}: ${a.account_no ? `account number ${a.account_no}` : 'add account number'}`}
              >
                <span className="font-semibold text-ink truncate">{a.name}</span>
                <span className={`text-sm font-semibold ${isTracked ? 'text-pos' : 'text-ink-2'}`}>
                  {isTracked ? 'Tracked' : 'Untracked'}
                </span>
                <ChevronRight className="w-4 h-4 text-ink-2 row-span-2" />
                <span className="text-[13px] text-ink-2 col-span-2">
                  {isTracked
                    ? a.imported_upto
                      ? `Imported up to ${fmtPeriod(a.imported_upto, a.imported_upto)}`
                      : a.last_imported_at
                      ? `Last imported ${fmtLong(a.last_imported_at)}`
                      : 'Tracked account'
                    : 'Transfers to it are set aside, not counted'}
                  {' · '}
                  {a.account_no ? (
                    <span className="font-mono">{a.account_no}</span>
                  ) : (
                    <span className="text-neg font-semibold">Add account number</span>
                  )}
                </span>
              </button>
            </li>
          );
        })}
      </ul>

      {/* Import history */}
      <h2 className="font-display font-bold text-lg text-ink px-4 mt-8 mb-2">
        Imports{importTotal > 0 ? ` · ${importTotal}` : ''}
      </h2>
      {importHistory.length === 0 ? (
        <ul className="list-none m-0 p-0 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
          <li className="p-6 text-center text-sm text-ink-2">No statements imported yet.</li>
        </ul>
      ) : (
        importYearGroups.map((group) => (
          <div key={group.year} className="mb-4">
            <h3 className="text-xs font-semibold uppercase tracking-wide text-ink-2 px-4 mb-1.5">
              {group.year}
            </h3>
            <ul className="list-none m-0 p-0 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
              {group.items.map((h) => (
                <li
                  key={h.id}
                  className="p-3 px-4 flex items-center justify-between border-t border-line first:border-t-0 min-h-[64px]"
                >
                  <div className="min-w-0 flex-1 pr-2">
                    <div className="flex items-center gap-2">
                      <span className="font-semibold text-ink truncate text-sm">
                        {h.account_name || h.provider || `Account ${h.account_id}`}
                      </span>
                      <span className="text-xs font-semibold text-pos px-1.5 py-0.5 rounded bg-pos/10">
                        Passed
                      </span>
                    </div>
                    {h.period_start && h.period_end && (
                      <div className="text-sm text-ink mt-0.5">{fmtPeriod(h.period_start, h.period_end)}</div>
                    )}
                    <div className="text-[13px] text-ink-2 mt-0.5">
                      Imported {fmtLong(h.imported_at)} · {h.total_rows || 0} rows
                    </div>
                  </div>

                  {/* Delete single button */}
                  <button
                    type="button"
                    onClick={() => {
                      haptic();
                      setDeleteTarget(h);
                    }}
                    className="w-11 h-11 rounded-xl flex items-center justify-center text-ink-2 hover:text-neg hover:bg-press active:bg-press transition-colors shrink-0"
                    aria-label={`Delete statement for ${h.account_name || h.provider || 'account'}`}
                  >
                    <Trash2 className="w-4 h-4 stroke-[2]" />
                  </button>
                </li>
              ))}
            </ul>
          </div>
        ))
      )}

      {importHistory.length < importTotal && (
        <div className="px-4 mt-2">
          <button
            type="button"
            disabled={loadingMore}
            onClick={() => {
              haptic();
              loadMore();
            }}
            className="w-full min-h-[48px] rounded-xl border border-line bg-sheet text-ink font-semibold text-sm hover:bg-press active:bg-press transition-colors disabled:opacity-50"
          >
            {loadingMore ? 'Loading...' : `Show more (${importTotal - importHistory.length} more)`}
          </button>
        </div>
      )}

      {/* Clear All Data Button */}
      {importTotal > 0 && (
        <div className="px-4 mt-8 mb-8">
          <button
            type="button"
            onClick={() => {
              haptic();
              setConfirmClearAll(true);
            }}
            className="w-full min-h-[48px] rounded-xl border border-dashed border-neg/40 text-neg font-semibold text-sm hover:bg-neg/5 active:bg-neg/10 transition-colors flex items-center justify-center gap-2"
          >
            <Trash2 className="w-4 h-4" />
            <span>Clear all imported data</span>
          </button>
        </div>
      )}

      {/* Delete Single Confirmation Sheet */}
      <BottomSheet
        isOpen={!!deleteTarget}
        onClose={() => setDeleteTarget(null)}
        title="Delete statement?"
      >
        {deleteTarget && (
          <div className="pt-2">
            <div className="flex items-start gap-3 p-3.5 rounded-xl bg-neg/10 text-neg mb-4">
              <AlertTriangle className="w-5 h-5 shrink-0 mt-0.5" />
              <div className="text-sm">
                This will delete the statement for{' '}
                <strong>{deleteTarget.account_name || deleteTarget.provider}</strong>
                {deleteTarget.period_start && deleteTarget.period_end && (
                  <> covering <strong>{fmtPeriod(deleteTarget.period_start, deleteTarget.period_end)}</strong></>
                )}{' '}
                and all of its{' '}
                <strong>{deleteTarget.total_rows || 0} transactions</strong>.
              </div>
            </div>

            <p className="text-sm text-ink-2 mb-6">
              Categorization rules and account setups will remain intact. Any cross-account transfer
              pairs involving these transactions will be recalculated.
            </p>

            <div className="space-y-2">
              <button
                type="button"
                disabled={deleting}
                onClick={handleDeleteSingle}
                className="w-full min-h-[50px] rounded-xl bg-neg text-sheet font-semibold text-base hover:opacity-90 active:opacity-80 transition-opacity disabled:opacity-50"
              >
                {deleting ? 'Deleting...' : 'Delete statement'}
              </button>

              <button
                type="button"
                disabled={deleting}
                onClick={() => setDeleteTarget(null)}
                className="w-full min-h-[46px] rounded-xl border border-line bg-sheet text-ink font-semibold text-sm hover:bg-press transition-colors"
              >
                Cancel
              </button>
            </div>
          </div>
        )}
      </BottomSheet>

      {/* Clear All Confirmation Sheet */}
      <BottomSheet
        isOpen={confirmClearAll}
        onClose={() => setConfirmClearAll(false)}
        title="Clear all imported data?"
      >
        <div className="pt-2">
          <div className="flex items-start gap-3 p-3.5 rounded-xl bg-neg/10 text-neg mb-4">
            <AlertTriangle className="w-5 h-5 shrink-0 mt-0.5" />
            <div className="text-sm">
              This will permanently delete <strong>all {importTotal} imported statements</strong>{' '}
              and all associated transactions.
            </div>
          </div>

          <p className="text-sm text-ink-2 mb-6">
            Accounts and custom categorization rules will not be affected. You will be able to start
            fresh by re-importing statements.
          </p>

          <div className="space-y-2">
            <button
              type="button"
              disabled={deleting}
              onClick={handleDeleteAll}
              className="w-full min-h-[50px] rounded-xl bg-neg text-sheet font-semibold text-base hover:opacity-90 active:opacity-80 transition-opacity disabled:opacity-50"
            >
              {deleting ? 'Clearing all data...' : 'Clear all imported data'}
            </button>

            <button
              type="button"
              disabled={deleting}
              onClick={() => setConfirmClearAll(false)}
              className="w-full min-h-[46px] rounded-xl border border-line bg-sheet text-ink font-semibold text-sm hover:bg-press transition-colors"
            >
              Cancel
            </button>
          </div>
        </div>
      </BottomSheet>

      {/* Statement Password Sheet */}
      <BottomSheet
        isOpen={!!lockedFile}
        onClose={() => {
          setLockedFile(null);
          setStatementPassword('');
          setPasswordError(null);
        }}
        title="Statement password"
      >
        {lockedFile && (
          <form
            className="pt-2"
            onSubmit={(e) => {
              e.preventDefault();
              handlePasswordSubmit();
            }}
          >
            <p className="text-sm text-ink-2 mb-4">
              <span className="font-semibold text-ink break-all">{lockedFile.name}</span> is locked by the
              bank. Enter the password the bank set for its e-statements. It is only used to open this file
              and is not saved.
            </p>
            <label className="block">
              <span className="block text-sm font-semibold text-ink mb-1.5">Password</span>
              <input
                type="password"
                autoComplete="off"
                value={statementPassword}
                onChange={(e) => setStatementPassword(e.target.value)}
                className="w-full bg-paper border border-line rounded-xl px-3.5 min-h-[48px] text-[17px] text-ink outline-none focus:border-ink"
              />
            </label>
            {passwordError && <p className="text-sm text-neg mt-2">{passwordError}</p>}

            <div className="space-y-2 mt-6">
              <button
                type="submit"
                disabled={uploading || !statementPassword}
                className="w-full min-h-[50px] rounded-xl bg-ink text-sheet font-semibold text-base hover:opacity-90 active:opacity-80 transition-opacity disabled:opacity-50"
              >
                {uploading ? 'Opening statement...' : 'Import statement'}
              </button>
              <button
                type="button"
                disabled={uploading}
                onClick={() => {
                  setLockedFile(null);
                  setStatementPassword('');
                  setPasswordError(null);
                }}
                className="w-full min-h-[46px] rounded-xl border border-line bg-sheet text-ink font-semibold text-sm hover:bg-press transition-colors"
              >
                Cancel
              </button>
            </div>
          </form>
        )}
      </BottomSheet>

      {/* Account Number Sheet */}
      <BottomSheet
        isOpen={!!editAccount}
        onClose={() => setEditAccount(null)}
        title={editAccount ? `${editAccount.name} account number` : 'Account number'}
      >
        {editAccount && (
          <div className="pt-2">
            <p className="text-sm text-ink-2 mb-4">
              Transfers from your other banks to this number count as moving your own money instead of
              spending. Some banks show only the destination number, not your name.
              {editAccount.provider === 'blu' && ' Blu fills this in automatically when you import a statement.'}
            </p>
            <label className="block">
              <span className="block text-sm font-semibold text-ink mb-1.5">Account number</span>
              <input
                type="text"
                inputMode="numeric"
                autoComplete="off"
                value={accountNoInput}
                onChange={(e) => setAccountNoInput(e.target.value)}
                placeholder="e.g. 0123456789"
                className="w-full bg-paper border border-line rounded-xl px-3.5 min-h-[48px] text-[17px] font-mono text-ink outline-none focus:border-ink"
              />
            </label>
            <p className="text-xs text-ink-2 mt-1.5 mb-6">Spaces and dashes are ignored. Leave empty to remove it.</p>

            <div className="space-y-2">
              <button
                type="button"
                disabled={savingAccountNo}
                onClick={handleSaveAccountNo}
                className="w-full min-h-[50px] rounded-xl bg-ink text-sheet font-semibold text-base hover:opacity-90 active:opacity-80 transition-opacity disabled:opacity-50"
              >
                {savingAccountNo ? 'Saving and re-checking transactions...' : 'Save'}
              </button>
              <button
                type="button"
                disabled={savingAccountNo}
                onClick={() => setEditAccount(null)}
                className="w-full min-h-[46px] rounded-xl border border-line bg-sheet text-ink font-semibold text-sm hover:bg-press transition-colors"
              >
                Cancel
              </button>
            </div>
          </div>
        )}
      </BottomSheet>
    </section>
  );
};
