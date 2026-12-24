import { profileQuery } from "../api/users";
import { loadTheRest } from "../parts";
import { navigate } from "../router";
import { useAuthStore } from "../store/authStore";
import type { TokenPair } from "../types/api";
import { queries } from "./query";

export async function signIn({ access, refresh }: TokenPair) {
  queries.clear(); // nothing of whoever was signed in before
  useAuthStore.getState().setTokens(access, refresh);
  await profileQuery.queryFn();
  navigate("/dashboard");
  loadTheRest(true);
}
