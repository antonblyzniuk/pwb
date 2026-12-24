import { api } from "../lib/api";
import { useAuthStore } from "../store/authStore";
import type { ApiCredential, ApiCredentialWithSecret, UserProfile } from "../types/api";

export const usersApi = {
  getProfile: () => api.get<UserProfile>("/user/my-info/"),
  updateProfile: (data: FormData | { first_name?: string; last_name?: string }) =>
    api.patch<UserProfile>("/user/my-info/", data),
  changePassword: (current_password: string, new_password: string) =>
    api.post<{ details: string }>("/user/change-password/", { current_password, new_password }),

  getApiKey: () => api.get<ApiCredential>("/user/api-key/"),
  createApiKey: () => api.post<ApiCredentialWithSecret>("/user/api-key/"),
  deleteApiKey: () => api.delete("/user/api-key/"),
  rotateApiKey: () => api.post<ApiCredentialWithSecret>("/user/api-key/rotate/"),
};

/** Who is signed in. The menu shows it, too. */
export const profileQuery = {
  queryKey: ["profile"],
  queryFn: async () => {
    const profile = await usersApi.getProfile();
    useAuthStore.getState().setUser(profile);
    return profile;
  },
};
