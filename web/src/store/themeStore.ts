import { create } from "../lib/store";

type Theme = "dark" | "light";

const apply = (theme: Theme) => document.documentElement.classList.toggle("dark", theme === "dark");

export const useThemeStore = create<{ theme: Theme; init(): void; toggle(): void }>((set) => ({
  theme: "dark", // as in the finished HTML of the first pages, until init() has looked

  init: () => {
    const saved = localStorage.getItem("theme") as Theme | null;
    const theme =
      saved ?? (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
    apply(theme);
    set({ theme });
  },

  toggle: () => {
    const theme = useThemeStore.getState().theme === "dark" ? "light" : "dark";
    localStorage.setItem("theme", theme);
    apply(theme);
    set({ theme });
  },
}));
