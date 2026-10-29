import React, { useEffect, useRef } from 'react';
import { X } from 'lucide-react';
import { haptic } from '../lib/format';

interface BottomSheetProps {
  isOpen: boolean;
  onClose: () => void;
  title: string;
  children: React.ReactNode;
}

export const BottomSheet: React.FC<BottomSheetProps> = ({
  isOpen,
  onClose,
  title,
  children,
}) => {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const touchStartY = useRef<number | null>(null);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;

    if (isOpen) {
      if (!dialog.open) {
        dialog.showModal();
        dialog.scrollTop = 0;
      }
    } else {
      if (dialog.open) {
        dialog.close();
      }
    }
  }, [isOpen]);

  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && isOpen) {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [isOpen, onClose]);

  const handleBackdropClick = (e: React.MouseEvent<HTMLDialogElement>) => {
    if (e.target === dialogRef.current) {
      haptic();
      onClose();
    }
  };

  const handleTouchStart = (e: React.TouchEvent<HTMLDialogElement>) => {
    if (dialogRef.current && dialogRef.current.scrollTop <= 0) {
      touchStartY.current = e.touches[0].clientY;
    }
  };

  const handleTouchMove = (e: React.TouchEvent<HTMLDialogElement>) => {
    if (touchStartY.current === null || !dialogRef.current) return;
    const dy = e.touches[0].clientY - touchStartY.current;
    if (dy > 0) {
      dialogRef.current.style.transform = `translateY(${dy}px)`;
    }
  };

  const handleTouchEnd = (e: React.TouchEvent<HTMLDialogElement>) => {
    if (touchStartY.current === null || !dialogRef.current) return;
    const dy = e.changedTouches[0].clientY - touchStartY.current;
    dialogRef.current.style.transform = '';
    touchStartY.current = null;
    if (dy > 80) {
      haptic();
      onClose();
    }
  };

  if (!isOpen) return null;

  return (
    <dialog
      ref={dialogRef}
      onClick={handleBackdropClick}
      onTouchStart={handleTouchStart}
      onTouchMove={handleTouchMove}
      onTouchEnd={handleTouchEnd}
      className="fixed inset-0 m-0 p-0 w-full max-w-full max-h-[88dvh] md:max-w-[480px] md:max-h-[80dvh] md:m-auto md:rounded-[20px] bg-sheet text-ink rounded-t-[20px] shadow-[0_-8px_30px_rgba(30,42,44,0.18)] overflow-y-auto overscroll-contain z-50 transition-transform backdrop:bg-[rgba(30,42,44,0.35)] backdrop:backdrop-blur-[1px] animate-in slide-in-from-bottom duration-200"
      style={{
        marginTop: 'auto',
        marginBottom: 0,
      }}
    >
      <div className="w-10 h-1 rounded-full bg-line mx-auto mt-2 mb-1 shrink-0" aria-hidden="true" />
      
      <div className="flex items-center px-5 py-2 sticky top-0 bg-sheet z-10">
        <h2 className="font-display font-bold text-xl flex-1 m-0">{title}</h2>
        <button
          type="button"
          onClick={() => {
            haptic();
            onClose();
          }}
          className="w-11 h-11 rounded-xl flex items-center justify-center text-ink-2 hover:bg-press active:bg-press transition-colors"
          aria-label="Close"
        >
          <X className="w-5 h-5" />
        </button>
      </div>

      <div className="px-5 pt-1 pb-[calc(20px+var(--safe-b))]">
        {children}
      </div>
    </dialog>
  );
};

