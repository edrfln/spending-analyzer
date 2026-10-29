import React, { useEffect, useRef, useState } from 'react';
import { Layout, TabType } from './components/Layout';
import { ToastProvider } from './components/Toast';
import { BreakdownView } from './features/breakdown/BreakdownView';
import { TransactionsView } from './features/transactions/TransactionsView';
import { ImportsView } from './features/imports/ImportsView';
import { RulesView } from './features/rules/RulesView';

export const App: React.FC = () => {
  const [currentTab, setCurrentTab] = useState<TabType>('breakdown');
  const [txSearchFilter, setTxSearchFilter] = useState<string>('');

  // True while the Transactions tab was opened from a Breakdown drill-down,
  // so the browser's back button returns to that drill-down.
  const openedFromBreakdown = useRef(false);

  const handleSelectMerchant = (merchant: string) => {
    setTxSearchFilter(merchant);
    setCurrentTab('transactions');
    openedFromBreakdown.current = true;
    window.history.pushState({ tab: 'transactions' }, '');
    window.scrollTo({ top: 0, behavior: 'smooth' });
  };

  useEffect(() => {
    const onPopState = (e: PopStateEvent) => {
      if (e.state?.tab === 'transactions') {
        setCurrentTab('transactions');
      } else if (openedFromBreakdown.current) {
        openedFromBreakdown.current = false;
        setTxSearchFilter('');
        setCurrentTab('breakdown');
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
          openedFromBreakdown.current = false;
          setCurrentTab(tab);
        }}
      >
        {/* Stay mounted so the drill-down path and period survive tab switches. */}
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

