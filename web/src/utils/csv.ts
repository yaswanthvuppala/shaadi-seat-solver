import type { AgeCategory, TableZone } from '../types/domain';

export interface ParsedCSVGuestRow {
  rowIndex: number;
  name: string;
  familyName: string;
  ageCategory: AgeCategory;
  wheelchairRequired: boolean;
  specialAssistance: string;
  avoidDraught: boolean;
  preferredZone: TableZone | '';
  mustSitWithNames: string[];
  mustSeparateFromNames: string[];
  notes: string;
  error?: string;
}

function splitCSVLine(line: string): string[] {
  const fields: string[] = [];
  let current = '';
  let inQuotes = false;
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (inQuotes) {
      if (ch === '"' && line[i + 1] === '"') {
        current += '"';
        i++;
      } else if (ch === '"') {
        inQuotes = false;
      } else {
        current += ch;
      }
    } else if (ch === '"') {
      inQuotes = true;
    } else if (ch === ',') {
      fields.push(current.trim());
      current = '';
    } else {
      current += ch;
    }
  }
  fields.push(current.trim());
  return fields;
}

function parseBool(raw: string | undefined): boolean {
  if (!raw) return false;
  const v = raw.trim().toLowerCase();
  return v === 'true' || v === 'yes' || v === 'y' || v === '1' || v === 'required';
}

function parseAge(raw: string | undefined): AgeCategory {
  const v = (raw ?? '').trim().toLowerCase();
  if (v === 'senior' || v === 'elder' || v === 'elderly') return 'senior';
  if (v === 'child' || v === 'kid') return 'child';
  return 'adult';
}

function parseZone(raw: string | undefined): TableZone | '' {
  const v = (raw ?? '').trim().toLowerCase();
  if (v === 'warm') return 'warm';
  if (v === 'vip') return 'vip';
  if (v === 'neutral' || v === 'standard') return 'neutral';
  if (v === 'near-door' || v === 'near door' || v === 'neardoor') return 'near-door';
  return '';
}

function splitList(raw: string | undefined): string[] {
  if (!raw) return [];
  return raw
    .split(/[;|]/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function findHeaderIndex(headers: string[], candidates: string[]): number {
  for (const c of candidates) {
    const idx = headers.indexOf(c);
    if (idx >= 0) return idx;
  }
  return -1;
}

export function parseGuestsCSV(csvText: string): { rows: ParsedCSVGuestRow[]; headerError?: string } {
  const lines = csvText
    .replace(/^\uFEFF/, '')
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean);

  if (lines.length === 0) {
    return { rows: [], headerError: 'CSV file is empty.' };
  }

  const rawHeaders = splitCSVLine(lines[0]).map((h) => h.toLowerCase().replace(/[^a-z0-9]+/g, '_'));
  const nameIdx = findHeaderIndex(rawHeaders, ['full_name', 'name', 'guest_name', 'guest']);
  if (nameIdx < 0) {
    return {
      rows: [],
      headerError:
        'Missing required "name" (or "Full name") column in header row. Example: name,family,ageCategory,wheelchair,specialAssistance,avoidDraught,preferredZone,mustSitWith,mustSeparateFrom,notes',
    };
  }

  const familyIdx = findHeaderIndex(rawHeaders, ['family', 'family_group', 'family_name', 'group', 'party']);
  const ageIdx = findHeaderIndex(rawHeaders, ['agecategory', 'age_category', 'age', 'category']);
  const wcIdx = findHeaderIndex(rawHeaders, ['wheelchair', 'wheelchair_access', 'wheelchair_required', 'wheelchairrequired', 'requireswheelchair', 'accessible']);
  const assistIdx = findHeaderIndex(rawHeaders, ['specialassistance', 'special_assistance', 'assistance', 'accessibility']);
  const draughtIdx = findHeaderIndex(rawHeaders, ['avoiddraught', 'avoid_draught', 'draught', 'draft', 'avoid_draft']);
  const zoneIdx = findHeaderIndex(rawHeaders, ['preferredzone', 'preferred_zone', 'zone', 'seating_zone']);
  const withIdx = findHeaderIndex(rawHeaders, ['mustsitwith', 'must_sit_with', 'sit_with', 'together']);
  const sepIdx = findHeaderIndex(rawHeaders, ['mustseparatefrom', 'must_separate_from', 'separate_from', 'apart']);
  const notesIdx = findHeaderIndex(rawHeaders, ['notes', 'instructions', 'additional_instructions', 'comments']);

  const rows: ParsedCSVGuestRow[] = [];
  for (let i = 1; i < lines.length; i++) {
    const cols = splitCSVLine(lines[i]);
    const name = (cols[nameIdx] ?? '').trim();
    const ageCategory = ageIdx >= 0 ? parseAge(cols[ageIdx]) : 'adult';
    const row: ParsedCSVGuestRow = {
      rowIndex: i + 1,
      name,
      familyName: familyIdx >= 0 ? (cols[familyIdx] ?? '').trim() : '',
      ageCategory,
      wheelchairRequired: wcIdx >= 0 ? parseBool(cols[wcIdx]) : false,
      specialAssistance: assistIdx >= 0 ? (cols[assistIdx] ?? '').trim() : '',
      avoidDraught: draughtIdx >= 0 ? parseBool(cols[draughtIdx]) : ageCategory === 'senior',
      preferredZone: zoneIdx >= 0 ? parseZone(cols[zoneIdx]) : '',
      mustSitWithNames: withIdx >= 0 ? splitList(cols[withIdx]) : [],
      mustSeparateFromNames: sepIdx >= 0 ? splitList(cols[sepIdx]) : [],
      notes: notesIdx >= 0 ? (cols[notesIdx] ?? '').trim() : '',
    };
    if (!name) {
      row.error = 'Missing guest name';
    }
    rows.push(row);
  }

  return { rows };
}

export const CSV_TEMPLATE = [
  'name,family,ageCategory,wheelchair,specialAssistance,avoidDraught,preferredZone,mustSitWith,mustSeparateFrom,notes',
  'Ramesh Kulkarni,Kulkarni Family,senior,yes,Needs wide aisle,yes,warm,Suresh Kulkarni,,Keep near heater',
  'Suresh Kulkarni,Kulkarni Family,adult,no,,no,warm,Ramesh Kulkarni,,',
].join('\n');

export interface ReferenceCandidate {
  id: string;
  name: string;
  source: 'existing' | 'csv';
}

export interface ReferenceResolution {
  rawName: string;
  status: 'resolved' | 'ambiguous' | 'unresolved' | 'self';
  matchedGuestId?: string;
  matchedLabel?: string;
  candidates: ReferenceCandidate[];
}

export interface CSVRowDiagnostics {
  rowIndex: number;
  tempId: string;
  isDuplicateExisting: boolean;
  mustSitWith: ReferenceResolution[];
  mustSeparateFrom: ReferenceResolution[];
}

export interface ResolvedCSVImportItem extends ParsedCSVGuestRow {
  tempId: string;
  mustSitWithIds: string[];
  mustSeparateFromIds: string[];
  finalNotes: string;
}

export function formatUnresolvedNote(kind: 'with' | 'separate', rawName: string): string {
  return kind === 'with'
    ? `Unresolved CSV rule: must sit with ${rawName}`
    : `Unresolved CSV rule: must separate from ${rawName}`;
}

export function makeCSVTempId(rowIndex: number): string {
  return `csv_row_${rowIndex}`;
}

export function resolveCSVReferences(
  rows: ParsedCSVGuestRow[],
  existingGuests: Array<{ id: string; name: string }>,
): CSVRowDiagnostics[] {
  const pool: ReferenceCandidate[] = [
    ...existingGuests.map((g) => ({ id: g.id, name: g.name, source: 'existing' as const })),
    ...rows
      .filter((r) => !r.error && r.name.trim())
      .map((r) => ({ id: makeCSVTempId(r.rowIndex), name: r.name.trim(), source: 'csv' as const })),
  ];

  const existingNames = new Set(existingGuests.map((g) => g.name.trim().toLowerCase()));

  const resolveOne = (rawName: string, selfId: string): ReferenceResolution => {
    const q = rawName.trim().toLowerCase();
    if (!q) {
      return { rawName, status: 'unresolved', candidates: [] };
    }

    const exact = pool.filter((c) => c.name.trim().toLowerCase() === q);
    if (exact.some((c) => c.id === selfId) && exact.length === 1) {
      return { rawName, status: 'self', candidates: [] };
    }
    const exactOther = exact.filter((c) => c.id !== selfId);
    if (exactOther.length === 1) {
      return {
        rawName,
        status: 'resolved',
        matchedGuestId: exactOther[0].id,
        matchedLabel: exactOther[0].name,
        candidates: exactOther,
      };
    }
    if (exactOther.length > 1) {
      return { rawName, status: 'ambiguous', candidates: exactOther };
    }

    const firstMatches = pool.filter(
      (c) => c.id !== selfId && c.name.trim().toLowerCase().split(/\s+/)[0] === q,
    );
    if (firstMatches.length === 1) {
      return {
        rawName,
        status: 'resolved',
        matchedGuestId: firstMatches[0].id,
        matchedLabel: firstMatches[0].name,
        candidates: firstMatches,
      };
    }
    if (firstMatches.length > 1) {
      return { rawName, status: 'ambiguous', candidates: firstMatches };
    }

    // Suggest close substring matches for typos.
    const fuzzy = pool.filter((c) => {
      if (c.id === selfId) return false;
      const lower = c.name.trim().toLowerCase();
      return lower.includes(q) || (q.length >= 3 && q.includes(lower.split(/\s+/)[0]));
    });
    return { rawName, status: 'unresolved', candidates: fuzzy.slice(0, 6) };
  };

  return rows.map((row) => {
    const tempId = makeCSVTempId(row.rowIndex);
    return {
      rowIndex: row.rowIndex,
      tempId,
      isDuplicateExisting: !row.error && existingNames.has(row.name.trim().toLowerCase()),
      mustSitWith: row.mustSitWithNames.map((n) => resolveOne(n, tempId)),
      mustSeparateFrom: row.mustSeparateFromNames.map((n) => resolveOne(n, tempId)),
    };
  });
}
