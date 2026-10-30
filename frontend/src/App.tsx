import React, { useEffect, useRef, useState } from 'react';
import { Layout, TabType } from './components/Layout';
import { ToastProvider } from './components/Toast';
import { BreakdownView } from './features/breakdown/BreakdownView';
import { TransactionsView } from './features/transactions/TransactionsView';
import { ImportsView } from './features/imports/ImportsView';
import { RulesView } from './features/rules/RulesView';
import { SummaryView } from './features/summary/SummaryView';

export const App: React.FC = () => {
  const [currentTab, setCurrentTab] = useState<TabType>('summary');
  const [txSearchFilter, setTxSearchFilter] = useState<string>('');

  // The tab that opened Transactions via a merchant tap (Breakdown drill-down or Summary),
  // so the browser's back button returns there.
  const openedFrom = useRef<TabType | null>(null);

  const handleSelectMerchant = (merchant: string, from: TabType = 'breakdown') => {
    setTxSearchFilter(merchant);
    setCurrentTab('transactions');
    openedFrom.current = from;
    if (from === 'summary') {
      // Tag the current entry so Back lands on Summary and Breakdown leaves its drill path alone.
      window.history.replaceState({ ...(window.history.state || {}), tab: 'summary' }, '');
    }
    window.history.pushState({ tab: 'transactions' }, '');
    window.scrollTo({ top: 0, behavior: 'smooth' });
  };

  useEffect(() => {
    const onPopState = (e: PopStateEvent) => {
      if (e.state?.tab === 'transactions') {
        setCurrentTab('transactions');
      } else if (openedFrom.current) {
        const origin = openedFrom.current;
        openedFrom.current = null;
        setTxSearchFilter('');
        setCurrentTab(origin);
      }
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  return (
    <ToastProvider>
      <Layout
        currentTab={currentTab}
        onTabChange={(tab) => {
          if (tab !== 'transactions') {
            setTxSearchFilter('');
          }
          openedFrom.current = null;
          setCurrentTab(tab);
        }}
      >
        {/* Summary and Breakdown stay mounted so the chosen month, drill-down path and period survive tab switches. */}
        <div hidden={currentTab !== 'summary'}>
          <SummaryView
            active={currentTab === 'summary'}
            onSelectMerchant={(merchant) => handleSelectMerchant(merchant, 'summary')}
          />
        </div>
        <div hidden={currentTab !== 'breakdown'}>
          <BreakdownView onSelectMerchant={handleSelectMerchant} />
        </div>
        {currentTab === 'transactions' && (
          <TransactionsView
            initialSearch={txSearchFilter}
            onClearInitialSearch={() => setTxSearchFilter('')}
          />
        )}
        {currentTab === 'imports' && <ImportsView />}
        {currentTab === 'rules' && <RulesView />}
      </Layout>
    </ToastProvider>
  );
};

export default App;

