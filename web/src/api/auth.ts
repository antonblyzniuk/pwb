import { api } from "../lib/api";
import type { TokenPair } from "../types/api";

interface NewUser {
  email: string;
  password: string;
  first_name: string;
  last_name: string;
}

export const authApi = {
  login: (email: string, password: string) =>
    api.post<TokenPair>("/token/", { email, password }, { open: true }),
  register: (user: NewUser) => api.post<TokenPair>("/user/register/", user, { open: true }),
};
