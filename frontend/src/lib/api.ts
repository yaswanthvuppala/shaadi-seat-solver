import type {
  CoverageResponse,
  NearbyPlacesResponse,
  PlaceMatch,
  NearbyReportsResponse,
  ReportInput,
  ReportOutput,
  RouteRequest,
  RouteResponse,
  WeatherResponse,
} from "@/types/api";
import { PLACES_NEARBY_RADIUS_M, REPORTS_NEARBY_RADIUS_M } from "@/lib/constants";

const DEFAULT_API_BASE_URL = "http://localhost:8000";

export function getApiBaseUrl(): string {
  const configured = process.env.NEXT_PUBLIC_API_BASE_URL?.trim();
  const base = configured && configured.length > 0 ? configured : DEFAULT_API_BASE_URL;
  return base.replace(/\/+$/, "");
}

export class ApiError extends Error {
  status: number;
  detail: string;

  constructor(status: number, detail: string) {
    super(detail);
    this.name = "ApiError";
    this.status = status;
    this.detail = detail;
  }
}

async function parseErrorDetail(response: Response): Promise<string> {
  try {
    const body = (await response.json()) as { detail?: unknown };
    if (typeof body.detail === "string") {
      return body.detail;
    }
    if (Array.isArray(body.detail) && body.detail.length > 0) {
      const first = body.detail[0] as { msg?: string };
      if (first?.msg) return first.msg;
    }
  } catch {
    // Ignore non-JSON error bodies
  }
  return `Request failed with status ${response.status}`;
}

async function requestJson<T>(path: string, init?: RequestInit): Promise<T> {
  const url = `${getApiBaseUrl()}${path}`;
  const headers: Record<string, string> = {
    ...(init?.headers as Record<string, string> | undefined),
  };
  if (init?.body !== undefined && !("Content-Type" in headers)) {
    headers["Content-Type"] = "application/json";
  }

  const response = await fetch(url, {
    ...init,
    headers,
  });

  if (!response.ok) {
    const detail = await parseErrorDetail(response);
    throw new ApiError(response.status, detail);
  }

  return (await response.json()) as T;
}

export function fetchCoverage(signal?: AbortSignal): Promise<CoverageResponse> {
  return requestJson<CoverageResponse>("/api/v1/coverage", { signal });
}

export async function searchPlaces(
  cityId: string, query: string, signal?: AbortSignal
): Promise<PlaceMatch[]> {
  const result = await requestJson<{ places: PlaceMatch[] }>("/api/v1/places/search", {
    method: "POST",
    body: JSON.stringify({ city_id: cityId, query }),
    cache: "no-store",
    signal,
  });
  return result.places;
}

export function fetchRoutes(
  payload: RouteRequest,
  signal?: AbortSignal
): Promise<RouteResponse> {
  return requestJson<RouteResponse>("/api/v1/route", {
    method: "POST",
    body: JSON.stringify(payload),
    signal,
  });
}

export function fetchWeather(
  lat: number,
  lng: number,
  signal?: AbortSignal
): Promise<WeatherResponse> {
  const params = new URLSearchParams({
    lat: String(lat),
    lng: String(lng),
  });
  return requestJson<WeatherResponse>(`/api/v1/weather?${params.toString()}`, {
    method: "GET",
    signal,
  });
}

export function fetchNearbyPlaces(
  lat: number,
  lng: number,
  radiusM: number = PLACES_NEARBY_RADIUS_M,
  signal?: AbortSignal,
  cityId?: string
): Promise<NearbyPlacesResponse> {
  const params = new URLSearchParams({
    lat: String(lat),
    lng: String(lng),
    radius_m: String(radiusM),
  });
  if (cityId) params.set("city_id", cityId);
  return requestJson<NearbyPlacesResponse>(`/api/v1/places/nearby?${params.toString()}`, {
    method: "GET",
    signal,
  });
}

export function fetchNearbyReports(
  lat: number,
  lng: number,
  radiusM: number = REPORTS_NEARBY_RADIUS_M,
  signal?: AbortSignal
): Promise<NearbyReportsResponse> {
  const clampedRadius = Math.min(radiusM, REPORTS_NEARBY_RADIUS_M);
  const params = new URLSearchParams({
    lat: String(lat),
    lng: String(lng),
    radius_m: String(clampedRadius),
  });
  return requestJson<NearbyReportsResponse>(`/api/v1/reports/nearby?${params.toString()}`, {
    method: "GET",
    signal,
  });
}

export function createReport(payload: ReportInput): Promise<ReportOutput> {
  return requestJson<ReportOutput>("/api/v1/reports", {
    method: "POST",
    body: JSON.stringify(payload),
  });
}
