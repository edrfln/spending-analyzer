import React, { useState, useEffect, useRef } from 'react';
import { Upload, Trash2, AlertTriangle, ChevronRight, ChevronDown } from 'lucide-react';
import { apiClient } from '../../api/client';
import { BottomSheet } from '../../components/BottomSheet';
import { useToast } from '../../components/Toast';
import { ImportHistoryView } from './ImportHistoryView';
import { fmtLong, fmtPeriod, haptic } from '../../lib/format';

// Statements shown per account before "View all" opens the full history page.
const LATEST_PER_ACCOUNT = 5;
const MAX_BATCH_FILES = 100;

// What one upload to POST /api/imports turned out to be.
type UploadOutcome =
  | { kind: 'imported'; rows: number; period: string; account: string; excluded: number }
  | { kind: 'duplicate'; period: string }
  | { kind: 'needs_password'; message: string | null }
  | { kind: 'failed'; message: string; network?: boolean };

type BatchStatus = 'queued' | 'uploading' | 'imported' | 'duplicate' | 'locked' | 'failed';

interface BatchItem {
  file: File;
  status: BatchStatus;
  detail?: string;
}

const BATCH_STATUS_LABEL: Record<BatchStatus, string> = {
  queued: 'Waiting',
  uploading: 'Importing...',
  imported: 'Imported',
  duplicate: 'Already imported',
  locked: 'Locked',
  failed: 'Failed',
};

const BATCH_STATUS_CLASS: Record<BatchStatus, string> = {
  queued: 'text-ink-2',
  uploading: 'text-ink',
  imported: 'text-pos',
  duplicate: 'text-ink-2',
  locked: 'text-neg',
  failed: 'text-neg',
};

// Rows a parser left out on purpose (GoPay purchases a bank account already has in its statement).
const excludedNote = (n: number, short = false): string => {
  if (!n) return '';
  return short
    ? `${n} paid from your bank accounts, not imported`
    : ` ${n} ${n === 1 ? 'row was' : 'rows were'} paid from your bank accounts and already in their statements, so ${n === 1 ? 'it was' : 'they were'} not imported.`;
};

export const ImportsView: React.FC = () => {
  const { showToast } = useToast();
  const fileInputRef = useRef<HTMLInputElement>(null);

  const [accounts, setAccounts] = useState<any[]>([]);
  // Latest few imports and the full count, per account id.
  const [accountImports, setAccountImports] = useState<Record<number, { items: any[]; total: number }>>({});
  const [importTotal, setImportTotal] = useState<number>(0);
  const [expandedAccounts, setExpandedAccounts] = useState<Set<number>>(new Set());
  const expandedInitialised = useRef<boolean>(false);
  // Full history page: null = closed, 0 = all accounts, otherwise that account's id.
  const [historyAccountId, setHistoryAccountId] = useState<number | null>(null);
  // Bumped after every reload so the open history page refetches too.
  const [dataVersion, setDataVersion] = useState<number>(0);
  const [uploading, setUploading] = useState<boolean>(false);

  // Delete state
  const [deleteTarget, setDeleteTarget] = useState<any | null>(null);
  const [confirmClearAll, setConfirmClearAll] = useState<boolean>(false);
  const [deleting, setDeleting] = useState<boolean>(false);

  // Password-protected statement waiting for its password
  const [lockedFile, setLockedFile] = useState<File | null>(null);
  const [statementPassword, setStatementPassword] = useState<string>('');
  const [passwordError, setPasswordError] = useState<string | null>(null);

  // Bulk import: one row per selected file. The password that last opened a locked statement
  // is kept in a ref only while the batch sheet is open and is never stored.
  const [batch, setBatch] = useState<BatchItem[] | null>(null);
  const [batchRunning, setBatchRunning] = useState<boolean>(false);
  const [batchProgress, setBatchProgress] = useState<{ done: number; total: number }>({ done: 0, total: 0 });
  const [batchPasswordInput, setBatchPasswordInput] = useState<string>('');
  const batchPassword = useRef<string>('');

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
      const acctRes = await apiClient.GET('/api/accounts');
      const accts = Array.isArray(acctRes.data) ? acctRes.data : [];
      if (Array.isArray(acctRes.data)) {
        setAccounts(accts);
      }

      const pages = await Promise.all(
        accts.map((a) =>
          apiClient.GET('/api/imports', {
            params: { query: { account_id: a.id, limit: LATEST_PER_ACCOUNT, offset: 0, sort: 'period_desc' } },
          })
        )
      );
      const next: Record<number, { items: any[]; total: number }> = {};
      let total = 0;
      accts.forEach((a, i) => {
        const data = pages[i].data;
        if (data) {
          next[a.id] = { items: data.items, total: data.total };
          total += data.total;
        }
      });
      setAccountImports(next);
      setImportTotal(total);
      setDataVersion((v) => v + 1);

      // Open the first account that has statements so the page doesn't start as a column of
      // closed rows; after that the user's own open/close choices stand.
      if (!expandedInitialised.current) {
        const first = accts.find((a) => (next[a.id]?.total ?? 0) > 0);
        if (first) setExpandedAccounts(new Set([first.id]));
        expandedInitialised.current = true;
      }
    } catch (err) {
      console.error('Failed to load accounts or imports', err);
    }
  };

  const toggleAccount = (id: number) => {
    setExpandedAccounts((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  useEffect(() => {
    loadData();
  }, []);

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(e.target.files ?? []);
    if (files.length === 0) return;
    haptic();
    if (files.length === 1) {
      await uploadStatement(files[0]);
      return;
    }
    if (files.length > MAX_BATCH_FILES) {
      showToast(`Select up to ${MAX_BATCH_FILES} statements at a time.`);
      if (fileInputRef.current) fileInputRef.current.value = '';
      return;
    }
    await startBatch(files);
  };

  const handlePasswordSubmit = async () => {
    if (!lockedFile || !statementPassword) return;
    haptic();
    await uploadStatement(lockedFile, statementPassword);
  };

  // Sends one statement and classifies the response without touching any UI state, so the
  // single-file and bulk flows share it.
  const postStatement = async (file: File, password?: string): Promise<UploadOutcome> => {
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
        return {
          kind: 'needs_password',
          message: password ? data.message || 'That password did not open the statement.' : null,
        };
      }
      if (!res.ok) {
        return { kind: 'failed', message: data?.message || data?.error || 'Import failed.' };
      }

      const period = fmtPeriod(data.period_start, data.period_end);
      // 200 = this exact file was imported before (201 = newly imported).
      if (res.status === 200 || data.duplicate) {
        return { kind: 'duplicate', period };
      }
      return {
        kind: 'imported',
        rows: data.total_rows ?? data.rows_inserted ?? 0,
        period,
        account: data.account_name || data.provider || file.name,
        excluded: data.excluded_rows ?? 0,
      };
    } catch (err: any) {
      console.error('File upload failed', err);
      return { kind: 'failed', message: err.message || 'Network error', network: true };
    }
  };

  // Uploads a single statement; a password-protected PDF opens the password sheet and is retried
  // from there. The password lives only in this sheet's state and is sent once.
  const uploadStatement = async (file: File, password?: string) => {
    setUploading(true);

    try {
      const out = await postStatement(file, password);

      if (out.kind === 'needs_password') {
        setLockedFile(file);
        setStatementPassword('');
        setPasswordError(out.message);
        return;
      }
      setLockedFile(null);
      setStatementPassword('');
      setPasswordError(null);

      if (out.kind === 'failed') {
        showToast(out.network ? `Upload error: ${out.message}` : `Import failed: ${out.message}`);
      } else if (out.kind === 'duplicate') {
        showToast(
          out.period
            ? `${file.name} (${out.period}) was already imported. Nothing changed.`
            : `${file.name} was already imported. Nothing changed.`
        );
      } else {
        const left = excludedNote(out.excluded);
        showToast(
          out.period
            ? `Imported ${out.rows} rows from ${out.account}, ${out.period}. Balance check passed.${left}`
            : `Imported ${out.rows} rows from ${file.name}. Balance check passed.${left}`
        );
      }

      if (out.kind !== 'failed' || !out.network) {
        await loadData();
      }
    } finally {
      setUploading(false);
      if (fileInputRef.current) {
        fileInputRef.current.value = '';
      }
    }
  };

  const updateBatchItem = (index: number, patch: Partial<BatchItem>) => {
    setBatch((prev) => (prev ? prev.map((it, i) => (i === index ? { ...it, ...patch } : it)) : prev));
  };

  // Uploads the statements at `indices` one at a time in selection order, so one slow or
  // failing file never blocks the rest and the database sees one write at a time. A statement
  // the bank locked is retried with the password that last opened one in this batch; if there is
  // none (or it is wrong) the file stays "Locked" for the password form. `password` is a
  // password the user just typed for files already known to be locked.
  const runBatch = async (files: File[], indices: number[], password?: string) => {
    setBatchRunning(true);
    setUploading(true);
    setBatchProgress({ done: 0, total: indices.length });
    try {
      for (const [position, index] of indices.entries()) {
        const file = files[index];
        updateBatchItem(index, { status: 'uploading', detail: undefined });

        const remembered = password || batchPassword.current || undefined;
        let out = password ? await postStatement(file, password) : await postStatement(file);
        let usedPassword = password;
        if (out.kind === 'needs_password' && !password && remembered) {
          out = await postStatement(file, remembered);
          usedPassword = remembered;
        }

        if (out.kind === 'needs_password') {
          updateBatchItem(index, {
            status: 'locked',
            detail: out.message ?? 'Needs the statement password.',
          });
        } else if (out.kind === 'failed') {
          updateBatchItem(index, { status: 'failed', detail: out.message });
        } else if (out.kind === 'duplicate') {
          if (usedPassword) batchPassword.current = usedPassword;
          updateBatchItem(index, { status: 'duplicate', detail: out.period || undefined });
        } else {
          if (usedPassword) batchPassword.current = usedPassword;
          updateBatchItem(index, {
            status: 'imported',
            detail: [out.period, `${out.rows} rows`, excludedNote(out.excluded, true)].filter(Boolean).join(' · '),
          });
        }
        setBatchProgress({ done: position + 1, total: indices.length });
      }
      await loadData();
    } finally {
      setBatchRunning(false);
      setUploading(false);
      if (fileInputRef.current) {
        fileInputRef.current.value = '';
      }
    }
  };

  const startBatch = async (files: File[]) => {
    batchPassword.current = '';
    setBatchPasswordInput('');
    setBatch(files.map((file) => ({ file, status: 'queued' as BatchStatus })));
    await runBatch(files, files.map((_, i) => i));
  };

  const handleBatchUnlock = async () => {
    if (!batch || !batchPasswordInput) return;
    haptic();
    const files = batch.map((it) => it.file);
    const lockedIndices = batch.flatMap((it, i) => (it.status === 'locked' ? [i] : []));
    const typed = batchPasswordInput;
    setBatchPasswordInput('');
    await runBatch(files, lockedIndices, typed);
  };

  const closeBatch = () => {
    if (batchRunning) return;
    batchPassword.current = '';
    setBatchPasswordInput('');
    setBatch(null);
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
      {historyAccountId !== null ? (
        <ImportHistoryView
          accounts={accounts}
          initialAccountId={historyAccountId || null}
          dataVersion={dataVersion}
          onBack={() => setHistoryAccountId(null)}
          onDelete={setDeleteTarget}
        />
      ) : (
      <>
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
          <span>{uploading ? (batchRunning ? 'Importing statements...' : 'Ingesting statement...') : 'Add statements'}</span>
        </label>
        <input
          ref={fileInputRef}
          id="file-upload"
          type="file"
          accept=".csv,.pdf,text/csv,application/pdf"
          multiple
          disabled={uploading}
          onChange={handleFileChange}
          className="sr-only"
        />
        <p className="text-center text-ink-2 text-sm mt-2 mb-6">
          Blu CSV, or a Jago, SeaBank, Bank Saqu or GoPay PDF. Select several files to import them in one go.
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

      {/* Import history, one accordion per account */}
      <h2 className="font-display font-bold text-lg text-ink px-4 mt-8 mb-2">
        Imports{importTotal > 0 ? ` · ${importTotal}` : ''}
      </h2>
      {importTotal === 0 ? (
        <ul className="list-none m-0 p-0 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
          <li className="p-6 text-center text-sm text-ink-2">No statements imported yet.</li>
        </ul>
      ) : (
        accounts
          .filter((a) => (accountImports[a.id]?.total ?? 0) > 0)
          .map((a) => {
            const { items, total } = accountImports[a.id];
            const open = expandedAccounts.has(a.id);
            const latest = items[0];
            return (
              <div
                key={a.id}
                className="mb-3 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden"
              >
                <button
                  type="button"
                  aria-expanded={open}
                  aria-controls={`account-imports-${a.id}`}
                  onClick={() => {
                    haptic();
                    toggleAccount(a.id);
                  }}
                  className="w-full min-h-[60px] px-4 py-2.5 flex items-center justify-between gap-3 text-left hover:bg-press active:bg-press transition-colors"
                >
                  <span className="min-w-0">
                    <span className="block font-semibold text-ink text-sm truncate">{a.name}</span>
                    <span className="block text-[13px] text-ink-2 mt-0.5">
                      {total} {total === 1 ? 'statement' : 'statements'}
                      {latest?.period_start && latest?.period_end && (
                        <> · latest {fmtPeriod(latest.period_start, latest.period_end)}</>
                      )}
                    </span>
                  </span>
                  <ChevronDown
                    className={`w-5 h-5 shrink-0 text-ink-2 stroke-[2] transition-transform ${open ? 'rotate-180' : ''}`}
                  />
                </button>

                {open && (
                  <div id={`account-imports-${a.id}`} className="border-t border-line">
                    <ul className="list-none m-0 p-0">
                      {items.map((h) => (
                        <li
                          key={h.id}
                          className="p-3 px-4 flex items-center justify-between border-t border-line first:border-t-0 min-h-[64px]"
                        >
                          <div className="min-w-0 flex-1 pr-2">
                            <div className="flex items-center gap-2">
                              {h.period_start && h.period_end ? (
                                <span className="font-semibold text-ink text-sm">
                                  {fmtPeriod(h.period_start, h.period_end)}
                                </span>
                              ) : (
                                <span className="font-semibold text-ink text-sm">Unknown period</span>
                              )}
                              <span className="text-xs font-semibold text-pos px-1.5 py-0.5 rounded bg-pos/10">
                                Passed
                              </span>
                            </div>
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
                            aria-label={`Delete statement for ${a.name}`}
                          >
                            <Trash2 className="w-4 h-4 stroke-[2]" />
                          </button>
                        </li>
                      ))}
                    </ul>
                    {total > items.length && (
                      <button
                        type="button"
                        onClick={() => {
                          haptic();
                          setHistoryAccountId(a.id);
                        }}
                        className="w-full min-h-[48px] px-4 border-t border-line flex items-center justify-between text-sm font-semibold text-ink hover:bg-press active:bg-press transition-colors"
                      >
                        <span>View all {total} statements</span>
                        <ChevronRight className="w-4 h-4 text-ink-2 stroke-[2]" />
                      </button>
                    )}
                  </div>
                )}
              </div>
            );
          })
      )}

      {importTotal > 0 && (
        <div className="px-4">
          <button
            type="button"
            onClick={() => {
              haptic();
              setHistoryAccountId(0);
            }}
            className="w-full min-h-[48px] rounded-xl border border-line bg-sheet text-ink font-semibold text-sm hover:bg-press active:bg-press transition-colors"
          >
            Open full history table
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

      </>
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

      {/* Bulk Import Sheet */}
      <BottomSheet isOpen={!!batch} onClose={closeBatch} title="Import statements">
        {batch && (() => {
          const count = (st: BatchStatus) => batch.filter((it) => it.status === st).length;
          const imported = count('imported');
          const duplicates = count('duplicate');
          const failed = count('failed');
          const locked = count('locked');
          const summary = [
            imported && `${imported} imported`,
            duplicates && `${duplicates} already imported`,
            locked && `${locked} locked`,
            failed && `${failed} failed`,
          ].filter(Boolean).join(' · ');
          return (
            <div className="pt-2">
              <p className="text-sm font-semibold text-ink mb-3">
                {batchRunning ? `Importing ${Math.min(batchProgress.done + 1, batchProgress.total)} of ${batchProgress.total}...` : summary || 'Nothing imported.'}
              </p>

              <ul className="list-none m-0 p-0 border border-line rounded-xl overflow-hidden mb-4">
                {batch.map((it, i) => (
                  <li key={i} className="px-3.5 py-2.5 border-t border-line first:border-t-0 flex items-start justify-between gap-3">
                    <div className="min-w-0">
                      <div className="text-sm text-ink break-all">{it.file.name}</div>
                      {it.detail && <div className="text-[13px] text-ink-2 mt-0.5">{it.detail}</div>}
                    </div>
                    <span className={`text-xs font-semibold shrink-0 mt-0.5 ${BATCH_STATUS_CLASS[it.status]}`}>
                      {BATCH_STATUS_LABEL[it.status]}
                    </span>
                  </li>
                ))}
              </ul>

              {!batchRunning && locked > 0 && (
                <form
                  className="mb-4"
                  onSubmit={(e) => {
                    e.preventDefault();
                    handleBatchUnlock();
                  }}
                >
                  <p className="text-sm text-ink-2 mb-3">
                    {locked === 1 ? '1 statement is' : `${locked} statements are`} locked by the bank. Enter the
                    e-statement password to open {locked === 1 ? 'it' : 'them'}. It is only used for this import
                    and is not saved.
                  </p>
                  <label className="block">
                    <span className="block text-sm font-semibold text-ink mb-1.5">Password</span>
                    <input
                      type="password"
                      autoComplete="off"
                      value={batchPasswordInput}
                      onChange={(e) => setBatchPasswordInput(e.target.value)}
                      className="w-full bg-paper border border-line rounded-xl px-3.5 min-h-[48px] text-[17px] text-ink outline-none focus:border-ink"
                    />
                  </label>
                  <button
                    type="submit"
                    disabled={!batchPasswordInput}
                    className="w-full min-h-[50px] mt-3 rounded-xl bg-ink text-sheet font-semibold text-base hover:opacity-90 active:opacity-80 transition-opacity disabled:opacity-50"
                  >
                    {locked === 1 ? 'Unlock and import' : `Unlock and import ${locked}`}
                  </button>
                </form>
              )}

              <button
                type="button"
                disabled={batchRunning}
                onClick={closeBatch}
                className="w-full min-h-[46px] rounded-xl border border-line bg-sheet text-ink font-semibold text-sm hover:bg-press transition-colors disabled:opacity-50"
              >
                {batchRunning ? 'Importing...' : 'Done'}
              </button>
            </div>
          );
        })()}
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
