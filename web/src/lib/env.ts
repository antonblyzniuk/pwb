declare global {
  interface Window {
    /** Written into the HTML by the server (server/internal/web/html.go). */
    _env_?: { API_BASE_URL?: string };
  }
}

/** The address of the API that people are told. The website itself asks on its own address. */
export const API_BASE_URL =
  (typeof window !== "undefined" && window._env_?.API_BASE_URL) || "http://localhost:8000";
