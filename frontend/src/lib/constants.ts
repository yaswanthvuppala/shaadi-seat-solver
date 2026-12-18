import type { CityArea, Coordinate, HazardCategory, RouteDisplayKey, RouteProfileKey } from "@/types/api";

export const MADHAPUR_CENTER: Coordinate = {
  lat: 17.448,
  lng: 78.39,
};

export const MADHAPUR_PILOT_BOUNDS = {
  south: 17.435,
  west: 78.375,
  north: 17.46,
  east: 78.405,
} as const;

export const MADHAPUR_AREA: CityArea = {
  id: "madhapur",
  name: "Madhapur demo",
  center: MADHAPUR_CENTER,
  bounds: [MADHAPUR_PILOT_BOUNDS.west, MADHAPUR_PILOT_BOUNDS.south, MADHAPUR_PILOT_BOUNDS.east, MADHAPUR_PILOT_BOUNDS.north],
};

export const DISCLAIMER_TEXT =
  "Safety-aware recommendation based on available data — not a guaranteed safe route.";

export interface DemoLocation {
  id: string;
  label: string;
  area: string;
  coord: Coordinate;
}

export const DEMO_LOCATIONS: DemoLocation[] = [
  {
    id: "madhapur-police",
    label: "Madhapur Police Station",
    area: "Hitech City Main Rd",
    coord: { lat: 17.4398726, lng: 78.3960744 },
  },
  {
    id: "vikram-hospitals",
    label: "Vikram Hospitals Junction",
    area: "Madhapur Rd",
    coord: { lat: 17.4408895, lng: 78.3922742 },
  },
  {
    id: "image-hospitals",
    label: "Image Hospitals",
    area: "Ayyappa Society Approach",
    coord: { lat: 17.4444337, lng: 78.3860746 },
  },
  {
    id: "hitec-city",
    label: "HITEC City / Cyber Towers",
    area: "Mindspace Rd",
    coord: { lat: 17.450236, lng: 78.379548 },
  },
  {
    id: "durgam-approach",
    label: "Durgam Cheruvu South",
    area: "Inorbit Mall Rd",
    coord: { lat: 17.4362542, lng: 78.3971552 },
  },
  {
    id: "hitec-west",
    label: "HITEC West / Mindspace",
    area: "Cyberabad",
    coord: { lat: 17.4536303, lng: 78.379383 },
  },
];

export interface DemoPresetPair {
  id: string;
  label: string;
  originId: string;
  destinationId: string;
}

export const DEMO_PRESET_PAIRS: DemoPresetPair[] = [
  {
    id: "vikram-to-hitec",
    label: "Vikram Hospitals → HITEC City",
    originId: "vikram-hospitals",
    destinationId: "hitec-city",
  },
  {
    id: "durgam-to-mindspace",
    label: "Durgam Cheruvu South → Mindspace",
    originId: "durgam-approach",
    destinationId: "hitec-west",
  },
  {
    id: "police-to-image",
    label: "Madhapur Police Station → Image Hospitals",
    originId: "madhapur-police",
    destinationId: "image-hospitals",
  },
];

export const ROUTE_PROFILE_ORDER: RouteProfileKey[] = [
  "balanced",
  "fastest",
  "infrastructure_preferred",
];

export const ROUTE_PROFILE_META: Record<
  RouteProfileKey,
  {
    label: string;
    shortDesc: string;
    color: string;
    badgeClass: string;
    ringClass: string;
  }
> = {
  balanced: {
    label: "Balanced",
    shortDesc: "Balances distance, lighting, sidewalks, facilities, weather, and reports",
    color: "#0d9488",
    badgeClass: "bg-teal-500/15 text-teal-200 border-teal-400/40",
    ringClass: "border-teal-400 ring-1 ring-teal-400/50",
  },
  fastest: {
    label: "Fastest",
    shortDesc: "Distance-minimizing pedestrian baseline",
    color: "#f59e0b",
    badgeClass: "bg-amber-500/15 text-amber-200 border-amber-400/40",
    ringClass: "border-amber-400 ring-1 ring-amber-400/50",
  },
  infrastructure_preferred: {
    label: "Infrastructure Preferred",
    shortDesc: "Strongly prioritizes lit paths, sidewalks, facilities, and low-traffic streets",
    color: "#6366f1",
    badgeClass: "bg-indigo-500/15 text-indigo-200 border-indigo-400/40",
    ringClass: "border-indigo-400 ring-1 ring-indigo-400/50",
  },
};

export const MAP_ROUTE_ORDER: RouteDisplayKey[] = [...ROUTE_PROFILE_ORDER, "alternative"];
export const MAP_ROUTE_META = {
  ...ROUTE_PROFILE_META,
  alternative: {
    label: "Alternative",
    shortDesc: "Another short walking path",
    color: "#38bdf8",
    badgeClass: "bg-sky-500/15 text-sky-200 border-sky-400/40",
    ringClass: "border-sky-400 ring-1 ring-sky-400/50",
  },
};

export const HAZARD_CATEGORY_LABELS: Record<HazardCategory, string> = {
  streetlight_not_working: "Streetlight Not Working",
  broken_pavement: "Broken Pavement",
  waterlogging: "Waterlogging",
  obstructed_footpath: "Obstructed Footpath",
  isolated_path: "Isolated Path",
};

export const FACILITY_CATEGORY_META: Record<
  string,
  { label: string; color: string; shortCode: string }
> = {
  hospital: { label: "Hospital", color: "#ef4444", shortCode: "H" },
  clinic: { label: "Clinic", color: "#fb7185", shortCode: "C" },
  police: { label: "Police", color: "#3b82f6", shortCode: "P" },
  pharmacy: { label: "Pharmacy", color: "#10b981", shortCode: "Rx" },
  street_lamp: { label: "Street Lamp", color: "#facc15", shortCode: "L" },
};

// Backend /api/v1/reports/nearby enforces MAX_SEARCH_RADIUS_M = 2000.
export const REPORTS_NEARBY_RADIUS_M = 2000;
export const PLACES_NEARBY_RADIUS_M = 2500;
export const MAX_REPORT_DESCRIPTION_LENGTH = 500;
