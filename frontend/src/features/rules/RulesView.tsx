import React, { useState, useEffect } from 'react';
import { Plus } from 'lucide-react';
import { apiClient } from '../../api/client';
import { BottomSheet } from '../../components/BottomSheet';
import { useToast } from '../../components/Toast';
import { haptic } from '../../lib/format';
import { getCategoryColor } from '../../lib/constants';

interface CategoryItem {
  id: number;
  name: string;
  color?: string;
}

export const RulesView: React.FC = () => {
  const { showToast } = useToast();
  const [rules, setRules] = useState<any[]>([]);
  const [categories, setCategories] = useState<CategoryItem[]>([]);
  const [addSheetOpen, setAddSheetOpen] = useState<boolean>(false);
  const [loading, setLoading] = useState<boolean>(true);

  // Form fields
  const [pattern, setPattern] = useState<string>('');
  const [chosenCatId, setChosenCatId] = useState<number | null>(null);
  const [submitting, setSubmitting] = useState<boolean>(false);

  const loadData = async () => {
    setLoading(true);
    try {
      const [rulesRes, catsRes] = await Promise.all([
        apiClient.GET('/api/rules'),
        apiClient.GET('/api/categories'),
      ]);

      if (Array.isArray(rulesRes.data)) {
        setRules(rulesRes.data);
      }
      if (Array.isArray(catsRes.data)) {
        setCategories(catsRes.data);
        if (catsRes.data.length > 0 && chosenCatId === null) {
          setChosenCatId(catsRes.data[0].id);
        }
      }
    } catch (err) {
      console.error('Failed to load rules or categories', err);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadData();
  }, []);

  const handleAddRule = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!pattern.trim() || chosenCatId === null) return;

    haptic();
    setSubmitting(true);
    try {
      const pat = pattern.trim().toUpperCase();
      await apiClient.POST('/api/rules', {
        body: {
          pattern: pat,
          category_id: chosenCatId,
          match_field: 'raw_description',
          priority: 100,
        },
      });

      const catName = categories.find((c) => c.id === chosenCatId)?.name || 'Category';
      showToast(`Rule added. “${pat}” now goes to ${catName}.`);
      setAddSheetOpen(false);
      setPattern('');
      await loadData();
    } catch (err) {
      console.error('Failed to add rule', err);
      showToast('Error adding rule.');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <section className="page animate-in fade-in duration-150">
      <header className="sticky top-0 z-30 bg-paper pt-[calc(10px+var(--safe-t))] px-4 pb-2.5 flex items-center justify-between min-h-[56px]">
        <h1 className="font-display font-bold text-2xl tracking-tight m-0 text-ink">Rules</h1>
        <button
          type="button"
          onClick={() => {
            haptic();
            setAddSheetOpen(true);
          }}
          className="w-11 h-11 rounded-xl flex items-center justify-center text-ink hover:bg-press active:bg-press transition-colors"
          aria-label="Add rule"
        >
          <Plus className="w-5 h-5 stroke-[2.2]" />
        </button>
      </header>

      <p className="px-4 text-ink-2 text-[15px] mb-3">
        When a description contains the text, the transaction gets that category. Earlier rules win.
      </p>

      <ul className="list-none m-0 p-0 bg-sheet border-y border-line md:border md:rounded-2xl md:mx-4 overflow-hidden">
        {loading && rules.length === 0 ? (
          <li className="p-6 text-center text-sm text-ink-2">Loading rules...</li>
        ) : rules.length === 0 ? (
          <li className="p-6 text-center text-sm text-ink-2">No categorization rules defined yet.</li>
        ) : (
          rules.map((r) => {
            const catName = r.category_name || 'Uncategorized';
            const c = getCategoryColor(catName);
            return (
              <li
                key={r.id || r.pattern}
                className="p-3.5 px-4 grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-0.5 items-center border-t border-line first:border-t-0 min-h-[60px]"
              >
                <span className="font-semibold text-ink truncate">
                  <code className="text-sm bg-paper px-2 py-0.5 rounded-md border border-line/60">
                    {r.pattern}
                  </code>
                </span>
                <span className="text-xs text-ink-2 text-right">Priority {r.priority}</span>
                <div className="text-[13px] text-ink-2 col-span-2 flex items-center gap-1.5 mt-0.5">
                  <span
                    className="w-2.5 h-2.5 rounded-[3px] shrink-0 inline-block"
                    style={{ backgroundColor: c }}
                  />
                  <span className="font-medium text-ink">{catName}</span>
                  {r.platform_name && <span>· {r.platform_name}</span>}
                  {r.merchant_name && <span>· {r.merchant_name}</span>}
                </div>
              </li>
            );
          })
        )}
      </ul>

      {/* Add Rule Bottom Sheet */}
      <BottomSheet
        isOpen={addSheetOpen}
        onClose={() => setAddSheetOpen(false)}
        title="Add a rule"
      >
        <form onSubmit={handleAddRule} className="space-y-4 mt-2">
          <label className="block text-sm font-semibold text-ink-2">
            When the description contains
            <input
              type="text"
              required
              placeholder="e.g. MIE GACOAN"
              value={pattern}
              onChange={(e) => setPattern(e.target.value)}
              className="mt-1.5 w-full min-h-[48px] px-3 rounded-xl border border-line bg-paper text-ink font-normal text-base outline-none focus:ring-1 focus:ring-ink"
            />
          </label>

          <label className="block text-sm font-semibold text-ink-2">
            Category
            <select
              value={chosenCatId ?? ''}
              onChange={(e) => setChosenCatId(Number(e.target.value))}
              className="mt-1.5 w-full min-h-[48px] px-3 rounded-xl border border-line bg-paper text-ink font-normal text-base outline-none focus:ring-1 focus:ring-ink"
            >
              {categories.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </label>

          <div className="pt-2">
            <button
              type="submit"
              disabled={submitting}
              className="w-full min-h-[50px] rounded-xl bg-ink text-sheet font-semibold text-base hover:opacity-90 active:opacity-80 transition-opacity disabled:opacity-50"
            >
              {submitting ? 'Adding...' : 'Add rule'}
            </button>
          </div>
        </form>
      </BottomSheet>
    </section>
  );
};
