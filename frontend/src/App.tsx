import React, { useState } from 'react';
import { Layout, TabType } from './components/Layout';
import { ToastProvider } from './components/Toast';
import { BreakdownView } from './features/breakdown/BreakdownView';
import { TransactionsView } from './features/transactions/TransactionsView';
import { ImportsView } from './features/imports/ImportsView';
import { RulesView } from './features/rules/RulesView';

export const App: React.FC = () => {
  const [currentTab, setCurrentTab] = useState<TabType>('breakdown');
  const [txSearchFilter, setTxSearchFilter] = useState<string>('');

  const handleSelectMerchant = (merchant: string) => {
    setTxSearchFilter(merchant);
    setCurrentTab('transactions');
    window.scrollTo({ top: 0, behavior: 'smooth' });
  };

  return (
    <ToastProvider>
      <Layout
        currentTab={currentTab}
        onTabChange={(tab) => {
          if (tab !== 'transactions') {
            setTxSearchFilter('');
          }
          setCurrentTab(tab);
        }}
      >
        {currentTab === 'breakdown' && (
          <BreakdownView onSelectMerchant={handleSelectMerchant} />
        )}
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

