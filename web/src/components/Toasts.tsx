/** Short messages at the bottom right that go away by themselves. */
import { create } from "../lib/store";
import { clsx } from "../lib/clsx";
import { AlertCircle, CheckCircle2, X } from "./Icons";

const MOST = 3;
const SHOWN_FOR = 4500;

interface Toast {
  id: number;
  type: "success" | "error";
  message: string;
}

const useToasts = create<{ toasts: Toast[]; change(to: (toasts: Toast[]) => Toast[]): void }>(
  (set) => ({
    toasts: [],
    change: (to) => set({ toasts: to(useToasts.getState().toasts) }),
  }),
);

let last = 0;
const dismiss = (id: number) =>
  useToasts.getState().change((toasts) => toasts.filter((t) => t.id !== id));

function show(type: Toast["type"], message: string) {
  const id = ++last;
  useToasts.getState().change((toasts) => [...toasts, { id, type, message }].slice(-MOST));
  setTimeout(() => dismiss(id), SHOWN_FOR);
}

export const toast = {
  success: (message: string) => show("success", message),
  error: (message: string) => show("error", message),
};

const styles = {
  success: { border: "border-green-500/60", icon: "text-green-400", bar: "bg-green-500", Icon: CheckCircle2 },
  error: { border: "border-red-500/60", icon: "text-red-400", bar: "bg-red-500", Icon: AlertCircle },
};

export function Toasts() {
  const { toasts } = useToasts();
  return (
    <div className="fixed bottom-4 right-4 z-[100] flex flex-col gap-2 max-w-sm w-full pointer-events-none">
      {toasts.map((t) => {
        const { border, icon, bar, Icon } = styles[t.type];
        return (
          <div
            key={t.id}
            className={clsx(
              "pointer-events-auto relative overflow-hidden",
              "flex items-start gap-3 rounded-xl p-4",
              "bg-slate-900/95 dark:bg-slate-950/95 backdrop-blur-xl",
              "border",
              border,
              "shadow-2xl animate-slide-in-right",
            )}
          >
            <div className={clsx("absolute left-0 top-0 bottom-0 w-0.5", bar)} />
            <span className={clsx("mt-0.5 shrink-0", icon)}>
              <Icon className="h-5 w-5" />
            </span>
            <p className="text-sm text-slate-200 flex-1 leading-relaxed">{t.message}</p>
            <button
              onClick={() => dismiss(t.id)}
              className="shrink-0 text-slate-500 hover:text-slate-300 transition-colors"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        );
      })}
    </div>
  );
}
