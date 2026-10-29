import React, { useState, useEffect, useRef } from 'react';
import { Upload } from 'lucide-react';
import { apiClient } from '../../api/client';
import { useToast } from '../../components/Toast';
import { fmtLong, haptic } from '../../lib/format';

export const ImportsView: React.FC = () => {
  const { showToast } = useToast();
  const fileInputRef = useRef<HTMLInputElement>(null);

  const [accounts, setAccounts] = useState<any[]>([]);
  const [importHistory, setImportHistory] = useState<any[]>([]);
  const [uploading, setUploading] = useState<boolean>(false);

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
        const errMsg = data?.error?.message || data?.message || 'Import failed.';
        showToast(`Import failed: ${errMsg}`);
      } else {
        const rows = data.total_rows ?? data.rows_inserted ?? 0;
        showToast(`Imported ${rows} rows from ${file.name}. Balance check passed.`);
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
          Blu CSV, Jago PDF, SeaBank PDF or GoPay. Opens Files on mobile.
        </p>
      </div>

      {/* Accounts List */}
      <h2 className="font-display font-bold text-lg text-ink px-4 mt-6 mb-2">Accounts</h2>
      <ul className="list-none m-0 p-0 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
        {accounts.map((a) => {
          const isTracked = !!a.is_tracked;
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
                  ? a.latest_transaction_date
                    ? `Imported up to ${fmtLong(a.latest_transaction_date)}`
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
          importHistory.map((h) => {
            const isOk = h.status === 'success';
            return (
              <li
                key={h.id || h.filename + h.imported_at}
                className="p-3.5 px-4 grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-0.5 items-center border-t border-line first:border-t-0 min-h-[60px]"
              >
                <span className="font-semibold text-ink truncate text-sm">{h.filename}</span>
                <span className={`text-sm font-semibold ${isOk ? 'text-pos' : 'text-neg'}`}>
                  {isOk ? 'Passed' : 'Failed'}
                </span>
                <span className="text-[13px] text-ink-2 col-span-2 break-words">
                  {isOk
                    ? `${fmtLong(h.imported_at)} · ${h.total_rows || 0} rows${
                        h.duplicate_rows ? `, ${h.duplicate_rows} duplicates skipped` : ''
                      }`
                    : `${fmtLong(h.imported_at)} · ${h.error_message || 'Balance check failed'}`}
                </span>
              </li>
            );
          })
        )}
      </ul>
    </section>
  );
};
