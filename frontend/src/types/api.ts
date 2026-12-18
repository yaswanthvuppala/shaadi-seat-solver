export type RouteProfileKey = "balanced" | "fastest" | "infrastructure_preferred";
export type RouteDisplayKey = RouteProfileKey | "alternative";
export type CrimeStatus = "off" | "unavailable" | "limited" | "available";

export interface CityArea {
  id: string;
  name: string;
  center: Coordinate;
  bounds: [number, number, number, number];
}

export interface CoverageResponse {
  version: string | null;
  search_available: boolean;
  cities: CityArea[];
}

export interface PlaceMatch extends Coordinate {
  place_id: string;
  name: string;
  address: string | null;
}

export type HazardCategory =
  | "streetlight_not_working"
  | "broken_pavement"
  | "waterlogging"
  | "obstructed_footpath"
  | "isolated_path";

export type WeatherStatus = "fresh" | "cached" | "stale" | "unavailable";
export type ExposureLevel = "low" | "moderate" | "high" | "unknown";

export interface Coordinate {
  lat: number;
  lng: number;
}

export interface SnappedNode {
  node_id: string;
  lat: number;
  lng: number;
  snap_distance_m: number;
}

export interface RoutePreferences {
  walking_speed_mps?: number;
  prefer_lit?: boolean;
  prefer_sidewalk?: boolean;
  prefer_facilities?: boolean;
  avoid_primary_roads?: boolean;
  w_d?: number | null;
  w_l?: number | null;
  w_p?: number | null;
  w_w?: number | null;
  w_r?: number | null;
  weather_aware?: boolean;
  w_weather?: number | null;
  w_reports?: number | null;
}

export interface RouteRequest {
  origin: Coordinate;
  destination: Coordinate;
  preferences?: RoutePreferences;
  algorithm?: "astar" | "dijkstra";
  city_id?: string;
  night_walk?: boolean;
}

export interface GeoJSONLineString {
  type: "LineString";
  coordinates: [number, number][];
}

export interface RouteWeights {
  w_d: number;
  w_l: number;
  w_p: number;
  w_w: number;
  w_r: number;
  w_weather: number;
  w_reports: number;
}

export interface CostBreakdown {
  distance: number;
  lighting: number;
  support_facilities: number;
  sidewalk: number;
  road_type: number;
  weather: number;
  reports: number;
}

export interface RouteSummary {
  lit_true_pct: number;
  lit_false_pct: number;
  lit_unknown_pct: number;
  sidewalk_true_pct: number;
  sidewalk_false_pct: number;
  sidewalk_unknown_pct: number;
  road_types: string[];
  nearest_facility_m: number | null;
  nearby_facilities_count: number;
}

export interface ReportOutput {
  report_id: string;
  category: HazardCategory;
  severity: number;
  lat: number;
  lng: number;
  description: string;
  reported_at: string;
  expires_at: string;
  verified: false;
}

export interface NearbyReport extends ReportOutput {
  distance_m: number;
}

export interface RouteOption {
  profile: RouteProfileKey;
  algorithm: "astar" | "dijkstra";
  geometry: GeoJSONLineString;
  coordinates: [number, number][];
  distance_m: number;
  estimated_time_min: number;
  route_cost: number;
  data_confidence: number;
  weights: RouteWeights;
  summary: RouteSummary;
  reasons: string[];
  active_reports: ReportOutput[];
  community_report_penalty: number;
  weather_penalty: number;
  cost_breakdown: CostBreakdown;
}

export interface RouteProfiles {
  fastest: RouteOption;
  balanced: RouteOption;
  infrastructure_preferred: RouteOption;
}

export interface RouteWeatherSummary {
  status: WeatherStatus | "disabled";
  available: boolean;
  exposure_score: number | null;
  observed_at: string | null;
}

export interface RankedRoute {
  route_id: RouteDisplayKey;
  route: RouteOption;
  safety_index: number | null;
  evidence_coverage: number;
  crime_coverage: number | null;
  crime_used: boolean;
  extra_distance_m: number;
  extra_time_min: number;
  detour_pct: number;
  detour_reason: string | null;
}

export interface RouteResponse {
  origin: Coordinate;
  destination: Coordinate;
  snapped_origin: SnappedNode;
  snapped_destination: SnappedNode;
  routes: RouteProfiles;
  disclaimer: string;
  weather: RouteWeatherSummary;
  reports_available: boolean;
  city_id?: string;
  night_walk?: boolean;
  ranked_routes?: RankedRoute[];
  crime_status?: CrimeStatus;
  crime_source?: string | null;
  crime_as_of?: string | null;
}

export interface WeatherResponse extends Coordinate {
  status: WeatherStatus;
  available: boolean;
  exposure_score: number;
  exposure_level: ExposureLevel;
  description: string;
  observed_at: string | null;
  temperature_c: number | null;
  apparent_temperature_c: number | null;
  relative_humidity_pct: number | null;
  precipitation_mm: number | null;
  precipitation_interval_seconds: number | null;
  wind_speed_kmh: number | null;
  wind_gusts_kmh: number | null;
  weather_code: number | null;
}

export interface NearbyFacility {
  facility_id: string;
  category: string;
  name: string | null;
  lat: number;
  lng: number;
  distance_m: number;
}

export interface NearbyPlacesResponse {
  center: Coordinate;
  radius_m: number;
  count: number;
  facilities: NearbyFacility[];
}

export interface ReportInput {
  category: HazardCategory;
  severity: number;
  lat: number;
  lng: number;
  description: string;
  city_id?: string;
}

export interface NearbyReportsResponse {
  center: Coordinate;
  radius_m: number;
  count: number;
  reports: NearbyReport[];
}
