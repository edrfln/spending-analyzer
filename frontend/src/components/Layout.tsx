import React from 'react';
import { LayoutDashboard, PieChart, List, FileText, SlidersHorizontal } from 'lucide-react';
import { haptic } from '../lib/format';

export type TabType = 'summary' | 'breakdown' | 'transactions' | 'imports' | 'rules';

interface LayoutProps {
  currentTab: TabType;
  onTabChange: (tab: TabType) => void;
  children: React.ReactNode;
}

const TABS: { id: TabType; label: string; icon: React.ComponentType<{ className?: string }> }[] = [
  { id: 'summary', label: 'Summary', icon: LayoutDashboard },
  { id: 'breakdown', label: 'Breakdown', icon: PieChart },
  { id: 'transactions', label: 'Transactions', icon: List },
  { id: 'imports', label: 'Imports', icon: FileText },
  { id: 'rules', label: 'Rules', icon: SlidersHorizontal },
];

export const Layout: React.FC<LayoutProps> = ({ currentTab, onTabChange, children }) => {
  return (
    <div className="min-h-screen bg-paper text-ink pb-[calc(var(--nav-h)+var(--safe-b))] md:pb-10 md:pl-24">
      <main className="max-w-[720px] mx-auto min-h-screen">
        {children}
      </main>

      {/* Navigation bar (Bottom for mobile, Left rail for desktop >= 760px) */}
      <nav
        aria-label="Main"
        className="fixed left-0 right-0 bottom-0 z-40 bg-sheet/95 backdrop-blur-md border-t border-line pb-[var(--safe-b)] flex md:top-0 md:bottom-0 md:right-auto md:w-24 md:flex-col md:justify-start md:pt-6 md:border-t-0 md:border-r"
      >
        {TABS.map(({ id, label, icon: Icon }) => {
          const isActive = currentTab === id;
          return (
            <button
              key={id}
              type="button"
              onClick={() => {
                haptic();
                onTabChange(id);
                window.scrollTo({ top: 0, behavior: 'smooth' });
              }}
              aria-current={isActive ? 'page' : undefined}
              className={`flex-1 md:flex-none h-16 md:h-20 flex flex-col items-center justify-center gap-1 text-xs font-semibold transition-colors ${
                isActive ? 'text-ink font-bold' : 'text-ink-2 hover:text-ink'
              }`}
            >
              <Icon className={`w-6 h-6 transition-transform ${isActive ? 'stroke-[2.2] scale-105' : 'stroke-[1.8]'}`} />
              <span>{label}</span>
            </button>
          );
        })}
      </nav>
    </div>
  );
};

