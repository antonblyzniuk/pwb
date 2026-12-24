import type { ComponentProps } from 'preact';
import { clsx } from '../../lib/clsx';

type InputProps = Omit<ComponentProps<'input'>, 'className' | 'id' | 'role'> & {
  className?: string;
  id?: string;
  label?: string;
  error?: string;
  hint?: string;
};

export function Input({ label, error, hint, className, id, ...props }: InputProps) {
    const inputId = id ?? label?.toLowerCase().replace(/\s+/g, '-');
    return (
      <div className="flex flex-col gap-1">
        {label && (
          <label htmlFor={inputId} className="text-sm font-medium text-slate-700 dark:text-slate-300 transition-theme">
            {label}
          </label>
        )}
        <input
          id={inputId}
          className={clsx(
            'w-full rounded-lg border px-3 py-2 text-sm placeholder-slate-400',
            'transition-all duration-200',
            'focus:outline-none focus:ring-2 focus:ring-primary-500/50 focus:border-primary-500',
            'dark:placeholder-slate-600',
            error
              ? 'border-red-400 bg-red-50 text-red-900 dark:border-red-500/60 dark:bg-red-950/30 dark:text-red-300'
              : [
                  'border-slate-200 bg-white text-slate-900',
                  'dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-100',
                  'dark:focus:border-primary-500 dark:focus:ring-primary-500/30',
                  'hover:border-slate-300 dark:hover:border-slate-600',
                ],
            'disabled:opacity-50 disabled:cursor-not-allowed',
            'dark:focus:ring-offset-slate-950',
            className,
          )}
          {...(props as object)}
        />
        {error && <p className="text-xs text-red-500 dark:text-red-400 animate-fade-in">{error}</p>}
        {hint && !error && <p className="text-xs text-slate-500 dark:text-slate-500">{hint}</p>}
      </div>
    );
}
