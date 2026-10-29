import React, { createContext, useContext, useState, useCallback, useRef } from 'react';

interface ToastContextValue {
  showToast: (message: string) => void;
}

const ToastContext = createContext<ToastContextValue>({
  showToast: () => {},
});

export const useToast = () => useContext(ToastContext);

export const ToastProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [message, setMessage] = useState<string | null>(null);
  const timerRef = useRef<number | null>(null);

  const showToast = useCallback((msg: string) => {
    setMessage(msg);
    if (timerRef.current) {
      window.clearTimeout(timerRef.current);
    }
    timerRef.current = window.setTimeout(() => {
      setMessage(null);
      timerRef.current = null;
    }, 3500);
  }, []);

  return (
    <ToastContext.Provider value={{ showToast }}>
      {children}
      {message && (
        <div
          role="status"
          className="fixed left-3 right-3 bottom-[calc(var(--nav-h)+var(--safe-b)+12px)] md:bottom-6 z-50 max-w-[520px] mx-auto bg-ink text-sheet px-3.5 py-3 rounded-2xl flex items-center gap-3 shadow-lg transition-all animate-in fade-in slide-in-from-bottom-4 duration-200 pointer-events-auto"
        >
          <span className="flex-1 text-[15px] font-medium">{message}</span>
        </div>
      )}
    </ToastContext.Provider>
  );
};

