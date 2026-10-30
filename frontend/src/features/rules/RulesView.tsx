import React, { useState, useEffect } from 'react';
import { Plus, Trash2, Edit2, AlertTriangle } from 'lucide-react';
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
  const [loading, setLoading] = useState<boolean>(true);

  // Add rule state
  const [addSheetOpen, setAddSheetOpen] = useState<boolean>(false);
  const [pattern, setPattern] = useState<string>('');
  const [chosenCatId, setChosenCatId] = useState<number | null>(null);
  const [priority, setPriority] = useState<number>(100);
  const [submitting, setSubmitting] = useState<boolean>(false);

  // Edit rule state
  const [editingRule, setEditingRule] = useState<any | null>(null);
  const [editPattern, setEditPattern] = useState<string>('');
  const [editCatId, setEditCatId] = useState<number | null>(null);
  const [editPriority, setEditPriority] = useState<number>(100);

  // Delete rule state
  const [ruleToDelete, setRuleToDelete] = useState<any | null>(null);
  const [deleting, setDeleting] = useState<boolean>(false);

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
      const res = await apiClient.POST('/api/rules', {
        body: {
          pattern: pat,
          category_id: chosenCatId,
          match_field: 'raw_description',
          priority: Number(priority) || 100,
        },
      });
      if (res.error) {
        showToast(`Failed to add rule: ${res.error.message || 'Error'}`);
        return;
      }

      const catName = categories.find((c) => c.id === chosenCatId)?.name || 'Category';
      showToast(`Rule added. “${pat}” now goes to ${catName}.`);
      setAddSheetOpen(false);
      setPattern('');
      setPriority(100);
      await loadData();
    } catch (err) {
      console.error('Failed to add rule', err);
      showToast('Error adding rule.');
    } finally {
      setSubmitting(false);
    }
  };

  const openEditRule = (rule: any) => {
    haptic();
    setEditingRule(rule);
    setEditPattern(rule.pattern || '');
    setEditCatId(rule.category_id || (categories.length > 0 ? categories[0].id : null));
    setEditPriority(rule.priority ?? 100);
  };

  const handleUpdateRule = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editingRule || !editPattern.trim() || editCatId === null) return;

    haptic();
    setSubmitting(true);
    try {
      const pat = editPattern.trim().toUpperCase();
      const res = await apiClient.PUT('/api/rules/{id}', {
        params: { path: { id: editingRule.id } },
        body: {
          pattern: pat,
          category_id: editCatId,
          match_field: editingRule.match_field || 'raw_description',
          priority: Number(editPriority) || 100,
        },
      });

      if (res.error) {
        showToast(`Failed to update: ${res.error.message || 'Error'}`);
      } else {
        const catName = categories.find((c) => c.id === editCatId)?.name || 'Category';
        showToast(`Rule updated. “${pat}” goes to ${catName}.`);
        setEditingRule(null);
        await loadData();
      }
    } catch (err: any) {
      console.error('Failed to update rule', err);
      showToast(`Error updating rule: ${err.message || 'Network error'}`);
    } finally {
      setSubmitting(false);
    }
  };

  const handleDeleteRule = async () => {
    if (!ruleToDelete) return;
    haptic();
    setDeleting(true);

    try {
      const res = await apiClient.DELETE('/api/rules/{id}', {
        params: { path: { id: ruleToDelete.id } },
      });

      if (res.error) {
        showToast(`Failed to delete rule: ${res.error.message || 'Error'}`);
      } else {
        showToast(`Rule “${ruleToDelete.pattern}” deleted.`);
        setRuleToDelete(null);
        setEditingRule(null);
        await loadData();
      }
    } catch (err: any) {
      console.error('Failed to delete rule', err);
      showToast(`Error deleting rule: ${err.message || 'Network error'}`);
    } finally {
      setDeleting(false);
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
                className="p-3.5 px-4 grid grid-cols-[minmax(0,1fr)_auto_auto] gap-x-3 gap-y-0.5 items-center border-t border-line first:border-t-0 min-h-[64px]"
              >
                {/* Main clickable area to edit */}
                <button
                  type="button"
                  onClick={() => openEditRule(r)}
                  className="text-left bg-transparent col-span-2 p-0 border-none cursor-pointer group"
                >
                  <div className="flex items-center gap-2">
                    <code className="text-sm bg-paper px-2 py-0.5 rounded-md border border-line/60 font-semibold group-hover:border-ink transition-colors">
                      {r.pattern}
                    </code>
                    <span className="text-xs text-ink-2">Priority {r.priority}</span>
                  </div>
                  <div className="text-[13px] text-ink-2 flex items-center gap-1.5 mt-1">
                    <span
                      className="w-2.5 h-2.5 rounded-[3px] shrink-0 inline-block"
                      style={{ backgroundColor: c }}
                    />
                    <span className="font-medium text-ink">{catName}</span>
                    {r.platform_name && <span>· {r.platform_name}</span>}
                    {r.merchant_name && <span>· {r.merchant_name}</span>}
                  </div>
                </button>

                {/* Action buttons */}
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    onClick={() => openEditRule(r)}
                    className="w-10 h-10 rounded-xl flex items-center justify-center text-ink-2 hover:text-ink hover:bg-press active:bg-press transition-colors"
                    aria-label={`Edit rule for ${r.pattern}`}
                  >
                    <Edit2 className="w-4 h-4 stroke-[2]" />
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      haptic();
                      setRuleToDelete(r);
                    }}
                    className="w-10 h-10 rounded-xl flex items-center justify-center text-ink-2 hover:text-neg hover:bg-press active:bg-press transition-colors"
                    aria-label={`Delete rule for ${r.pattern}`}
                  >
                    <Trash2 className="w-4 h-4 stroke-[2]" />
                  </button>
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

          <label className="block text-sm font-semibold text-ink-2">
            Priority (higher numbers match first)
            <input
              type="number"
              value={priority}
              onChange={(e) => setPriority(Number(e.target.value))}
              className="mt-1.5 w-full min-h-[48px] px-3 rounded-xl border border-line bg-paper text-ink font-normal text-base outline-none focus:ring-1 focus:ring-ink"
            />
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

      {/* Edit Rule Bottom Sheet */}
      <BottomSheet
        isOpen={!!editingRule}
        onClose={() => setEditingRule(null)}
        title="Edit rule"
      >
        {editingRule && (
          <form onSubmit={handleUpdateRule} className="space-y-4 mt-2">
            <label className="block text-sm font-semibold text-ink-2">
              When the description contains
              <input
                type="text"
                required
                placeholder="e.g. MIE GACOAN"
                value={editPattern}
                onChange={(e) => setEditPattern(e.target.value)}
                className="mt-1.5 w-full min-h-[48px] px-3 rounded-xl border border-line bg-paper text-ink font-normal text-base outline-none focus:ring-1 focus:ring-ink"
              />
            </label>

            <label className="block text-sm font-semibold text-ink-2">
              Category
              <select
                value={editCatId ?? ''}
                onChange={(e) => setEditCatId(Number(e.target.value))}
                className="mt-1.5 w-full min-h-[48px] px-3 rounded-xl border border-line bg-paper text-ink font-normal text-base outline-none focus:ring-1 focus:ring-ink"
              >
                {categories.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </label>

            <label className="block text-sm font-semibold text-ink-2">
              Priority
              <input
                type="number"
                value={editPriority}
                onChange={(e) => setEditPriority(Number(e.target.value))}
                className="mt-1.5 w-full min-h-[48px] px-3 rounded-xl border border-line bg-paper text-ink font-normal text-base outline-none focus:ring-1 focus:ring-ink"
              />
            </label>

            <div className="pt-2 space-y-2">
              <button
                type="submit"
                disabled={submitting}
                className="w-full min-h-[50px] rounded-xl bg-ink text-sheet font-semibold text-base hover:opacity-90 active:opacity-80 transition-opacity disabled:opacity-50"
              >
                {submitting ? 'Saving...' : 'Save changes'}
              </button>

              <button
                type="button"
                onClick={() => {
                  setRuleToDelete(editingRule);
                }}
                className="w-full min-h-[46px] rounded-xl border border-neg/40 text-neg font-semibold text-sm hover:bg-neg/5 active:bg-neg/10 transition-colors flex items-center justify-center gap-1.5"
              >
                <Trash2 className="w-4 h-4" />
                <span>Delete this rule</span>
              </button>
            </div>
          </form>
        )}
      </BottomSheet>

      {/* Delete Rule Confirmation Sheet */}
      <BottomSheet
        isOpen={!!ruleToDelete}
        onClose={() => setRuleToDelete(null)}
        title="Delete rule?"
      >
        {ruleToDelete && (
          <div className="pt-2">
            <div className="flex items-start gap-3 p-3.5 rounded-xl bg-neg/10 text-neg mb-4">
              <AlertTriangle className="w-5 h-5 shrink-0 mt-0.5" />
              <div className="text-sm">
                Delete rule matching <code>{ruleToDelete.pattern}</code>?
              </div>
            </div>

            <p className="text-sm text-ink-2 mb-6">
              Transactions previously categorized by this rule will be recalculated. Any manual category
              overrides will remain preserved.
            </p>

            <div className="space-y-2">
              <button
                type="button"
                disabled={deleting}
                onClick={handleDeleteRule}
                className="w-full min-h-[50px] rounded-xl bg-neg text-sheet font-semibold text-base hover:opacity-90 active:opacity-80 transition-opacity disabled:opacity-50"
              >
                {deleting ? 'Deleting...' : 'Delete rule'}
              </button>

              <button
                type="button"
                disabled={deleting}
                onClick={() => setRuleToDelete(null)}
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
