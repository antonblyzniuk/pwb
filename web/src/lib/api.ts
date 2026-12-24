import { useAuthStore } from "../store/authStore";
import type { ApiError } from "../types/api";

const TIMEOUT = 30_000;

/** What went wrong with a request. `status` is missing when there was no answer at all. */
export class RequestError extends Error {
  constructor(
    message: string,
    readonly status?: number,
    readonly data?: unknown,
  ) {
    super(message);
  }
}

interface Options {
  params?: Record<string, string | number>;
  /** Without a sign-in: the answer 401 then is an answer, not the end of the session. */
  open?: boolean;
}

async function send<T>(method: string, path: string, body?: unknown, { params, open }: Options = {}): Promise<T> {
  const token = open ? null : localStorage.getItem("access_token");
  const headers: Record<string, string> = {};
  if (token) headers.Authorization = `Bearer ${token}`;
  if (body !== undefined && !(body instanceof FormData)) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(body);
  }
  const query = params ? `?${new URLSearchParams(params as Record<string, string>)}` : "";
  let response: Response;
  let text: string;
  const limit = new AbortController();
  const timer = setTimeout(() => limit.abort(), TIMEOUT);
  try {
    response = await fetch(`/api/v1${path}${query}`, { method, headers, body: body as BodyInit, signal: limit.signal });
    text = await response.text();
  } catch {
    throw new RequestError(limit.signal.aborted ? `timeout of ${TIMEOUT}ms exceeded` : "Network Error");
  } finally {
    clearTimeout(timer);
  }
  let data: unknown;
  try {
    data = text && JSON.parse(text);
  } catch {
    data = undefined; // not from the API, but from something in between
  }
  if (!response.ok) {
    throw new RequestError(`Request failed with status code ${response.status}`, response.status, data);
  }
  return data as T;
}

/** A new access token. Requests that fail together share one. */
let refreshing: Promise<void> | undefined;
async function refresh() {
  const { access } = await send<{ access: string }>(
    "POST",
    "/token/refresh/",
    { refresh: localStorage.getItem("refresh_token") },
    { open: true },
  );
  localStorage.setItem("access_token", access);
}

async function request<T>(method: string, path: string, body?: unknown, options: Options = {}): Promise<T> {
  const used = localStorage.getItem("access_token");
  try {
    return await send<T>(method, path, body, options);
  } catch (error) {
    if (options.open || (error as RequestError).status !== 401) throw error;
  }
  // Another request may have got a new token since this one was sent.
  if (localStorage.getItem("access_token") === used) {
    try {
      await (refreshing ??= refresh().finally(() => (refreshing = undefined)));
    } catch (error) {
      useAuthStore.getState().logout();
      window.location.href = "/login";
      throw error;
    }
  }
  return send<T>(method, path, body, options);
}

export const api = {
  get: <T>(path: string, options?: Options) => request<T>("GET", path, undefined, options),
  post: <T>(path: string, body?: unknown, options?: Options) => request<T>("POST", path, body, options),
  patch: <T>(path: string, body: unknown) => request<T>("PATCH", path, body),
  delete: (path: string) => request<unknown>("DELETE", path),
};

/** The API's own words when it gave some. */
export function extractErrorMessage(error: unknown): string {
  if (error instanceof RequestError) {
    const data = error.data as ApiError | undefined;
    if (data?.detail) return data.detail;
    const fields = Object.entries(data ?? {})
      .filter(([, v]) => v)
      .map(([k, v]) => {
        if (Array.isArray(v)) return `${k}: ${v.join(", ")}`;
        return typeof v === "string" ? `${k}: ${v}` : k;
      });
    return fields.join(" | ") || error.message;
  }
  return error instanceof Error ? error.message : "An unexpected error occurred";
}
