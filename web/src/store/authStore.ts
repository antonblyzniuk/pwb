import { create } from "../lib/store";
import type { UserProfile } from "../types/api";

interface Auth {
  user: UserProfile | null;
  isAuthenticated: boolean;
  setTokens(access: string, refresh: string): void;
  setUser(user: UserProfile): void;
  logout(): void;
}

/** The two tokens are kept between visits, so whoever is signed in stays on the page they open. */
const signedIn = () =>
  typeof document !== "undefined" &&
  !!localStorage.getItem("access_token") &&
  !!localStorage.getItem("refresh_token");

export const useAuthStore = create<Auth>((set) => ({
  user: null,
  isAuthenticated: signedIn(),

  setTokens: (access, refresh) => {
    localStorage.setItem("access_token", access);
    localStorage.setItem("refresh_token", refresh);
    set({ isAuthenticated: true });
  },
  setUser: (user) => set({ user }),
  logout: () => {
    localStorage.removeItem("access_token");
    localStorage.removeItem("refresh_token");
    set({ user: null, isAuthenticated: false });
  },
}));
