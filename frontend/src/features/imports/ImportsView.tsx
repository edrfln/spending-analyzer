import React, { useState, useEffect, useRef } from 'react';
import { Upload, Trash2, AlertTriangle } from 'lucide-react';
import { apiClient } from '../../api/client';
import { BottomSheet } from '../../components/BottomSheet';
import { useToast } from '../../components/Toast';
import { fmtLong, fmtPeriod, haptic } from '../../lib/format';

export const ImportsView: React.FC = () => {
  const { showToast } = useToast();
  const fileInputRef = useRef<HTMLInputElement>(null);

  const [accounts, setAccounts] = useState<any[]>([]);
  const [importHistory, setImportHistory] = useState<any[]>([]);
  const [uploading, setUploading] = useState<boolean>(false);

  // Delete state
  const [deleteTarget, setDeleteTarget] = useState<any | null>(null);
  const [confirmClearAll, setConfirmClearAll] = useState<boolean>(false);
  const [deleting, setDeleting] = useState<boolean>(false);

  const loadData = async () => {
    try {
      const [acctRes, impRes] = await Promise.all([
        apiClient.GET('/api/accounts'),
        apiClient.GET('/api/imports'),
      ]);

      if (Array.isArray(acctRes.data)) {
        setAccounts(acctRes.data);
      }
      if (Array.isArray(impRes.data)) {
        setImportHistory(impRes.data);
      }
    } catch (err) {
      console.error('Failed to load accounts or imports', err);
    }
  };

  useEffect(() => {
    loadData();
  }, []);

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;

    haptic();
    setUploading(true);

    try {
      const formData = new FormData();
      formData.append('file', file);

      const res = await fetch('/api/imports', {
        method: 'POST',
        body: formData,
      });

      const data = await res.json();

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
          Blu CSV, Jago PDF or SeaBank PDF. Opens Files on mobile.
        </p>
      </div>

      {/* Accounts List */}
      <h2 className="font-display font-bold text-lg text-ink px-4 mt-6 mb-2">Accounts</h2>
      <ul className="list-none m-0 p-0 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
        {accounts.map((a) => {
          const isTracked = !!a.tracked;
          return (
            <li
              key={a.id || a.key || a.name}
              className="p-3.5 px-4 grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-0.5 items-center border-t border-line first:border-t-0 min-h-[60px]"
            >
              <span className="font-semibold text-ink truncate">{a.name}</span>
              <span className={`text-sm font-semibold ${isTracked ? 'text-pos' : 'text-ink-2'}`}>
                {isTracked ? 'Tracked' : 'Untracked'}
              </span>
              <span className="text-[13px] text-ink-2 col-span-2">
                {isTracked
                  ? a.imported_upto
                    ? `Imported up to ${fmtPeriod(a.imported_upto, a.imported_upto)}`
                    : a.last_imported_at
                    ? `Last imported ${fmtLong(a.last_imported_at)}`
                    : 'Tracked account'
                  : 'Transfers to it are set aside, not counted'}
              </span>
            </li>
          );
        })}
      </ul>

      {/* Recent Imports */}
      <h2 className="font-display font-bold text-lg text-ink px-4 mt-8 mb-2">Recent imports</h2>
      <ul className="list-none m-0 p-0 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
        {importHistory.length === 0 ? (
          <li className="p-6 text-center text-sm text-ink-2">No statements imported yet.</li>
        ) : (
          importHistory.map((h) => (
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
          ))
        )}
      </ul>

      {/* Clear All Data Button */}
      {importHistory.length > 0 && (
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
              This will permanently delete <strong>all {importHistory.length} imported statements</strong>{' '}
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
    </section>
  );
};
