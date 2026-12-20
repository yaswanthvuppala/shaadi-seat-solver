import { useMemo, useState } from 'react';
import {
  Accessibility,
  AlertTriangle,
  Crown,
  Flame,
  Search,
  Swords,
  Wind,
} from 'lucide-react';
import type { Group, Guest, SeatingPlan, Table } from '../types/domain';
import { formatZoneLabel, getGroupColor } from '../utils/palette';

type TableFilter = 'all' | 'changed' | 'issues' | 'accessible' | 'warm_vip';

interface TableGridProps {
  plan: SeatingPlan;
  movedGuestIds: Set<string>;
  newGuestIds: Set<string>;
  pulseHighlights: boolean;
  onSelectTable: (tableId: string) => void;
}

const INITIAL_RENDER_CAP = 48;

export function TableGrid({
  plan,
  movedGuestIds,
  newGuestIds,
  pulseHighlights,
  onSelectTable,
}: TableGridProps) {
  const [query, setQuery] = useState('');
  const [filter, setFilter] = useState<TableFilter>('all');
  const [showAll, setShowAll] = useState(false);

  const guestMap = useMemo(() => {
    const m = new Map<string, Guest>();
    for (const g of plan.guests) m.set(g.id, g);
    return m;
  }, [plan.guests]);

  const groupMap = useMemo(() => {
    const m = new Map<string, Group>();
    for (const grp of plan.groups ?? []) m.set(grp.id, grp);
    return m;
  }, [plan.groups]);

  // Identify guests participating in active must_separate rules for subtle chip iconography.
  const conflictGuestSet = useMemo(() => {
    const s = new Set<string>();
    for (const c of plan.constraints ?? []) {
      if (c.active !== false && c.type === 'must_separate') {
        for (const gid of c.guestIds) s.add(gid);
      }
    }
    return s;
  }, [plan.constraints]);

  const tableIssueSet = useMemo(() => {
    const hard = new Set<string>();
    const soft = new Set<string>();
    for (const v of plan.violations ?? []) {
      if (!v.tableId) continue;
      if (v.severity === 'hard') hard.add(v.tableId);
      else soft.add(v.tableId);
    }
    return { hard, soft };
  }, [plan.violations]);

  const orderedTables = useMemo(() => {
    const list = [...plan.tables].sort((a, b) => (a.sortOrder ?? 0) - (b.sortOrder ?? 0));
    const q = query.trim().toLowerCase();

    const filtered = list.filter((tbl) => {
      const gIds = plan.tableGuests?.[tbl.id] ?? [];
      const hasChanged = gIds.some((id) => movedGuestIds.has(id) || newGuestIds.has(id));
      const hasIssue =
        tableIssueSet.hard.has(tbl.id) ||
        tableIssueSet.soft.has(tbl.id) ||
        gIds.length > tbl.capacity;

      if (filter === 'changed' && !hasChanged) return false;
      if (filter === 'issues' && !hasIssue) return false;
      if (filter === 'accessible' && !tbl.wheelchairAccessible) return false;
      if (filter === 'warm_vip' && tbl.zone !== 'warm' && tbl.zone !== 'vip') return false;

      if (!q) return true;
      if (tbl.label.toLowerCase().includes(q) || tbl.zone.toLowerCase().includes(q)) return true;
      return gIds.some((id) => {
        const g = guestMap.get(id);
        if (!g) return false;
        if (g.name.toLowerCase().includes(q)) return true;
        const grp = g.groupId ? groupMap.get(g.groupId) : undefined;
        return grp ? grp.name.toLowerCase().includes(q) : false;
      });
    });

    // When tables are many and no search/filter is active, prioritize changed or conflicted tables first
    // so judges immediately spot updates even on 1,500-guest runs.
    if (filter === 'all' && !q && (movedGuestIds.size > 0 || newGuestIds.size > 0)) {
      filtered.sort((a, b) => {
        const aCh = (plan.tableGuests?.[a.id] ?? []).some((id) => movedGuestIds.has(id) || newGuestIds.has(id)) ? 0 : 1;
        const bCh = (plan.tableGuests?.[b.id] ?? []).some((id) => movedGuestIds.has(id) || newGuestIds.has(id)) ? 0 : 1;
        if (aCh !== bCh) return aCh - bCh;
        return (a.sortOrder ?? 0) - (b.sortOrder ?? 0);
      });
    }

    return filtered;
  }, [plan.tables, plan.tableGuests, query, filter, movedGuestIds, newGuestIds, tableIssueSet, guestMap, groupMap]);

  const visibleTables =
    showAll || orderedTables.length <= INITIAL_RENDER_CAP
      ? orderedTables
      : orderedTables.slice(0, INITIAL_RENDER_CAP);

  const hasDisruption = movedGuestIds.size > 0 || newGuestIds.size > 0;

  return (
    <section style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
      <div className="glass-card toolbar-card">
        <div className="search-box">
          <Search size={15} color="var(--ink-muted)" />
          <input
            type="text"
            placeholder={`Search ${plan.guests.length} guests, families, or ${plan.tables.length} tables…`}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setShowAll(false);
            }}
          />
        </div>

        <div className="filter-pills">
          <button
            type="button"
            className={`filter-pill ${filter === 'all' ? 'filter-pill-active' : ''}`}
            onClick={() => setFilter('all')}
          >
            All ({plan.tables.length})
          </button>
          {hasDisruption && (
            <button
              type="button"
              className={`filter-pill ${filter === 'changed' ? 'filter-pill-active' : ''}`}
              onClick={() => setFilter('changed')}
            >
              Moved / New
            </button>
          )}
          <button
            type="button"
            className={`filter-pill ${filter === 'issues' ? 'filter-pill-active' : ''}`}
            onClick={() => setFilter('issues')}
          >
            Conflicts / Relaxed
          </button>
          <button
            type="button"
            className={`filter-pill ${filter === 'accessible' ? 'filter-pill-active' : ''}`}
            onClick={() => setFilter('accessible')}
          >
            Accessible
          </button>
          <button
            type="button"
            className={`filter-pill ${filter === 'warm_vip' ? 'filter-pill-active' : ''}`}
            onClick={() => setFilter('warm_vip')}
          >
            Warm &amp; VIP
          </button>
        </div>
      </div>

      {visibleTables.length === 0 ? (
        <div className="glass-card empty-state">
          No tables match the current filter. Try clearing the search or filter pill.
        </div>
      ) : (
        <div className="tables-grid">
          {visibleTables.map((tbl) => (
            <TableCard
              key={tbl.id}
              table={tbl}
              guestIds={plan.tableGuests?.[tbl.id] ?? []}
              guestMap={guestMap}
              groupMap={groupMap}
              conflictGuestSet={conflictGuestSet}
              hasHardIssue={tableIssueSet.hard.has(tbl.id)}
              movedGuestIds={movedGuestIds}
              newGuestIds={newGuestIds}
              pulseHighlights={pulseHighlights}
              onClick={() => onSelectTable(tbl.id)}
            />
          ))}
        </div>
      )}

      {!showAll && orderedTables.length > INITIAL_RENDER_CAP && (
        <div className="show-more-wrap">
          <button type="button" className="btn btn-glass" onClick={() => setShowAll(true)}>
            Show all {orderedTables.length} tables ({orderedTables.length - INITIAL_RENDER_CAP} more)
          </button>
        </div>
      )}
    </section>
  );
}

interface TableCardProps {
  table: Table;
  guestIds: string[];
  guestMap: Map<string, Guest>;
  groupMap: Map<string, Group>;
  conflictGuestSet: Set<string>;
  hasHardIssue: boolean;
  movedGuestIds: Set<string>;
  newGuestIds: Set<string>;
  pulseHighlights: boolean;
  onClick: () => void;
}

function TableCard({
  table,
  guestIds,
  guestMap,
  groupMap,
  conflictGuestSet,
  hasHardIssue,
  movedGuestIds,
  newGuestIds,
  pulseHighlights,
  onClick,
}: TableCardProps) {
  const occ = guestIds.length;
  const overCap = occ > table.capacity;
  const pct = table.capacity > 0 ? Math.min(100, Math.round((occ / table.capacity) * 100)) : 0;
  const hasChanged = guestIds.some((id) => movedGuestIds.has(id) || newGuestIds.has(id));

  const zoneClass =
    table.zone === 'vip'
      ? 'tag-vip'
      : table.zone === 'warm'
        ? 'tag-warm'
        : table.zone === 'dancefloor'
          ? 'tag-dance'
          : table.zone === 'near-door'
            ? 'tag-draught'
            : 'tag-standard';

  return (
    <article
      className={`glass-card table-card ${hasHardIssue || overCap ? 'table-card-conflict' : ''} ${hasChanged ? 'table-card-changed' : ''}`}
      onClick={onClick}
      tabIndex={0}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          onClick();
        }
      }}
    >
      <div className="table-card-header">
        <div>
          <h3 className="table-title">{table.label}</h3>
          <div className="table-tags">
            <span className={`tag ${zoneClass}`}>
              {table.zone === 'vip' && <Crown size={11} />}
              {table.zone === 'warm' && <Flame size={11} />}
              {formatZoneLabel(table.zone)}
            </span>
            {table.wheelchairAccessible && (
              <span className="tag tag-accessible">
                <Accessibility size={11} />
                Accessible
              </span>
            )}
            {table.nearDoorOrDraught && (
              <span className="tag tag-draught">
                <Wind size={11} />
                Near Door / Draught
              </span>
            )}
            {hasChanged && <span className="tag tag-updated">Updated</span>}
          </div>
        </div>

        <div className="cap-meta">
          <span className={overCap ? 'text-rose' : ''}>
            {occ} / {table.capacity}
          </span>
          {(hasHardIssue || overCap) && (
            <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: '3px' }}>
              <AlertTriangle size={14} color="var(--rose)" />
            </div>
          )}
        </div>
      </div>

      <div className="cap-bar-track" aria-hidden="true">
        <div
          className={`cap-bar-fill ${overCap ? 'cap-bar-over' : ''}`}
          style={{ width: `${pct}%` }}
        />
      </div>

      <div className="guest-chips">
        {occ === 0 ? (
          <span style={{ fontSize: '0.76rem', color: 'var(--ink-muted)' }}>No guests seated yet</span>
        ) : (
          guestIds.map((gid) => {
            const g = guestMap.get(gid);
            if (!g) return null;
            const isMoved = movedGuestIds.has(gid);
            const isNew = newGuestIds.has(gid);
            const dotColor = getGroupColor(g.groupId, groupMap);

            return (
              <span
                key={gid}
                className={`guest-chip ${isMoved ? 'guest-chip-moved' : ''} ${isNew ? 'guest-chip-new' : ''} ${(isMoved || isNew) && pulseHighlights ? 'guest-chip-pulse' : ''}`}
                title={`${g.name}${g.groupId ? ` · ${groupMap.get(g.groupId)?.name ?? g.groupId}` : ''}`}
              >
                <span className="family-dot" style={{ backgroundColor: dotColor }} />
                <span className="guest-chip-name">{g.name}</span>
                {g.requiresWheelchair && (
                  <Accessibility size={12} color="var(--emerald)" aria-label="Wheelchair" />
                )}
                {(g.isSenior || g.avoidDraught) && (
                  <Wind size={12} color="var(--amber)" aria-label="Avoid Draught" />
                )}
                {g.preferredZone === 'warm' && (
                  <Flame size={11} color="#d97706" aria-label="Prefers Warm Zone" />
                )}
                {g.preferredZone === 'vip' && (
                  <Crown size={11} color="#7c3aed" aria-label="Prefers VIP" />
                )}
                {conflictGuestSet.has(gid) && (
                  <Swords size={11} color="var(--rose)" aria-label="Must-Separate rule" />
                )}
                {isNew && <span className="chip-mini-badge chip-badge-new">New</span>}
                {!isNew && isMoved && <span className="chip-mini-badge chip-badge-moved">Moved</span>}
              </span>
            );
          })
        )}
      </div>
    </article>
  );
}
