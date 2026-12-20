import type { Group, TableZone } from '../types/domain';

const FALLBACK_COLORS = [
  '#4f46e5',
  '#d97706',
  '#059669',
  '#e11d48',
  '#0284c7',
  '#7c3aed',
  '#db2777',
  '#0d9488',
];

export function getGroupColor(groupId: string | undefined, groupMap: Map<string, Group>): string {
  if (!groupId) return '#94a3b8';
  const grp = groupMap.get(groupId);
  if (grp?.color) return grp.color;
  let hash = 0;
  for (let i = 0; i < groupId.length; i++) {
    hash = (hash * 31 + groupId.charCodeAt(i)) | 0;
  }
  return FALLBACK_COLORS[Math.abs(hash) % FALLBACK_COLORS.length];
}

export function formatZoneLabel(zone: TableZone | undefined): string {
  switch (zone) {
    case 'vip':
      return 'VIP';
    case 'warm':
      return 'Warm';
    case 'dancefloor':
      return 'Dancefloor';
    case 'near-door':
      return 'Near Door';
    case 'neutral':
    case 'standard':
      return 'Neutral';
    default:
      return 'No preference';
  }
}

export function formatAgeLabel(age?: string, isSenior?: boolean): string {
  if (age === 'child') return 'Child';
  if (age === 'senior' || isSenior) return 'Senior';
  return 'Adult';
}
