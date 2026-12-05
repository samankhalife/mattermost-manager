import {
  clearTokens,
  getAccessToken,
  getRefreshToken,
  storeTokenResponse,
  type TokenResponse,
} from "../auth/token-manager";

export type ApiError = { status: number; message: string; details?: unknown };
export class HttpError extends Error {
  readonly status: number;
  readonly details?: unknown;
  constructor(error: ApiError) {
    super(error.message);
    this.name = "HttpError";
    this.status = error.status;
    this.details = error.details;
  }
}
const parseBody = async (response: Response): Promise<unknown> => {
  const type = response.headers.get("content-type") ?? "";
  if (response.status === 204) return undefined;
  return type.includes("application/json") ? response.json() : response.text();
};
const authPaths = new Set(["/api/v1/auth/login", "/api/v1/auth/refresh"]);
let refreshPromise: Promise<void> | undefined;

async function request<T>(
  path: string,
  init: RequestInit,
  retry: boolean,
): Promise<T> {
  const accessToken = getAccessToken();
  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  if (init.body && !headers.has("Content-Type"))
    headers.set("Content-Type", "application/json");
  if (accessToken && !authPaths.has(path))
    headers.set("Authorization", `Bearer ${accessToken}`);
  const response = await fetch(path, { ...init, headers, credentials: "omit" });
  if (
    response.status === 401 &&
    retry &&
    !authPaths.has(path) &&
    getRefreshToken()
  ) {
    await refreshAccessToken();
    return request<T>(path, init, false);
  }
  const body = await parseBody(response);
  if (!response.ok) {
    const message =
      typeof body === "object" && body !== null && "message" in body
        ? String(body.message)
        : `Request failed (${response.status})`;
    throw new HttpError({ status: response.status, message, details: body });
  }
  return body as T;
}

export async function refreshAccessToken() {
  if (refreshPromise) return refreshPromise;
  const refreshToken = getRefreshToken();
  if (!refreshToken)
    throw new HttpError({ status: 401, message: "Authentication required" });
  refreshPromise = (async () => {
    try {
      const response = await request<TokenResponse>(
        "/api/v1/auth/refresh",
        {
          method: "POST",
          body: JSON.stringify({ refresh_token: refreshToken }),
        },
        false,
      );
      storeTokenResponse(response);
    } catch (error) {
      clearTokens();
      throw error;
    } finally {
      refreshPromise = undefined;
    }
  })();
  return refreshPromise;
}

export function apiFetch<T>(path: string, init: RequestInit = {}): Promise<T> {
  return request<T>(path, init, true);
}

async function requestBlob(
  path: string,
  init: RequestInit,
  retry: boolean,
): Promise<{ blob: Blob; filename?: string }> {
  const accessToken = getAccessToken();
  const headers = new Headers(init.headers);
  headers.set("Accept", "text/csv");
  if (accessToken && !authPaths.has(path))
    headers.set("Authorization", `Bearer ${accessToken}`);
  const response = await fetch(path, { ...init, headers, credentials: "omit" });
  if (
    response.status === 401 &&
    retry &&
    !authPaths.has(path) &&
    getRefreshToken()
  ) {
    await refreshAccessToken();
    return requestBlob(path, init, false);
  }
  if (!response.ok) {
    const body = await parseBody(response);
    const message =
      typeof body === "object" && body !== null && "message" in body
        ? String(body.message)
        : `Request failed (${response.status})`;
    throw new HttpError({ status: response.status, message, details: body });
  }
  const disposition = response.headers.get("content-disposition") ?? "";
  const filename = disposition.match(/filename="?([^";]+)"?/i)?.[1];
  return { blob: await response.blob(), filename };
}

export function apiBlob(
  path: string,
  init: RequestInit = {},
): Promise<{ blob: Blob; filename?: string }> {
  return requestBlob(path, init, true);
}
