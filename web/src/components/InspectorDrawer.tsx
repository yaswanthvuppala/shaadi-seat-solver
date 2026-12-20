import { useMemo } from 'react';
import {
  Accessibility,
  AlertTriangle,
  ArrowRight,
  Crown,
  Flame,
  SlidersHorizontal,
  Swords,
  Wind,
  X,
} from 'lucide-react';
import type { Group, Guest, SeatingPlan } from '../types/domain';
import { formatZoneLabel, getGroupColor } from '../utils/palette';
import type { InspectorMode } from './MetricsStrip';

export type DrawerTab = 'table' | InspectorMode;

interface InspectorDrawerProps {
  plan: SeatingPlan;
  tab: DrawerTab;
  selectedTableId: string | null;
  movedGuestIds: Set<string>;
  newGuestIds: Set<string>;
  onChangeTab: (tab: DrawerTab) => void;
  onSelectTable: (tableId: string) => void;
  onClose: () => void;
}

export function InspectorDrawer({
  plan,
  tab,
  selectedTableId,
  movedGuestIds,
  newGuestIds,
  onChangeTab,
  onSelectTable,
  onClose,
}: InspectorDrawerProps) {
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

  const tableMap = useMemo(() => {
    const m = new Map(plan.tables.map((t) => [t.id, t]));
    return m;
  }, [plan.tables]);

  const selectedTable = selectedTableId ? tableMap.get(selectedTableId) : plan.tables[0];
  const seatedIds = selectedTable ? plan.tableGuests?.[selectedTable.id] ?? [] : [];

  const hardViolations = useMemo(
    () => (plan.violations ?? []).filter((v) => v.severity === 'hard'),
    [plan.violations],
  );
  const softViolations = useMemo(
    () => (plan.violations ?? []).filter((v) => v.severity === 'soft'),
    [plan.violations],
  );

  // Map guest -> active must_separate partner descriptions
  const separationNotes = useMemo(() => {
    const map = new Map<string, string[]>();
    for (const c of plan.constraints ?? []) {
      if (c.active === false || c.type !== 'must_separate' || c.guestIds.length !== 2) continue;
      const [a, b] = c.guestIds;
      const ga = guestMap.get(a);
      const gb = guestMap.get(b);
      if (!ga || !gb) continue;
      const tblB = tableMap.get(plan.assignments?.[b] ?? '');
      const tblA = tableMap.get(plan.assignments?.[a] ?? '');
      map.set(a, [
        ...(map.get(a) ?? []),
        `Separated from ${gb.name}${tblB ? ` (at ${tblB.label})` : ''}${c.reason ? ` — ${c.reason}` : ''}`,
      ]);
      map.set(b, [
        ...(map.get(b) ?? []),
        `Separated from ${ga.name}${tblA ? ` (at ${tblA.label})` : ''}${c.reason ? ` — ${c.reason}` : ''}`,
      ]);
    }
    return map;
  }, [plan.constraints, plan.assignments, guestMap, tableMap]);

  return (
    <div
      className="backdrop-blur-overlay drawer-right"
      role="dialog"
      aria-modal="true"
      aria-label="Seating Inspector"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <aside className="glass-drawer">
        <div className="modal-header" style={{ marginBottom: 0 }}>
          <div>
            <h2 style={{ margin: 0, fontSize: '1.08rem', fontWeight: 700 }}>
              {tab === 'table' && selectedTable
                ? selectedTable.label
                : tab === 'disruption'
                  ? 'Minimal Disruption Log'
                  : 'Constraint Audit'}
            </h2>
            <p style={{ margin: '3px 0 0', fontSize: '0.78rem', color: 'var(--ink-secondary)' }}>
              {plan.name} · v{plan.version}
            </p>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close inspector">
            <X size={16} />
          </button>
        </div>

        <div className="drawer-tabs" role="tablist">
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'table'}
            className={`drawer-tab ${tab === 'table' ? 'drawer-tab-active' : ''}`}
            onClick={() => onChangeTab('table')}
          >
            Table
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'conflicts' || tab === 'soft'}
            className={`drawer-tab ${tab === 'conflicts' || tab === 'soft' ? 'drawer-tab-active' : ''}`}
            onClick={() => onChangeTab(hardViolations.length > 0 ? 'conflicts' : 'soft')}
          >
            Rules ({hardViolations.length + softViolations.length})
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'disruption'}
            className={`drawer-tab ${tab === 'disruption' ? 'drawer-tab-active' : ''}`}
            onClick={() => onChangeTab('disruption')}
          >
            Moves ({plan.disruption?.movedCount ?? 0})
          </button>
        </div>

        {/* TAB 1: TABLE INSPECTOR */}
        {tab === 'table' && selectedTable && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
            <div className="glass-subtle" style={{ padding: '12px 14px' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '8px' }}>
                <span style={{ fontSize: '0.82rem', fontWeight: 700 }}>Table Attributes</span>
                <span style={{ fontSize: '0.82rem', fontWeight: 700, color: seatedIds.length > selectedTable.capacity ? 'var(--rose)' : 'var(--ink-primary)' }}>
                  {seatedIds.length} / {selectedTable.capacity} seated
                </span>
              </div>
              <div className="table-tags" style={{ marginTop: 0 }}>
                <span className="tag tag-standard">{formatZoneLabel(selectedTable.zone)}</span>
                {selectedTable.wheelchairAccessible && (
                  <span className="tag tag-accessible">
                    <Accessibility size={11} /> Wheelchair Accessible
                  </span>
                )}
                {selectedTable.nearDoorOrDraught && (
                  <span className="tag tag-draught">
                    <Wind size={11} /> Near Door / Draught
                  </span>
                )}
              </div>
            </div>

            {/* Table-specific violations */}
            {(plan.violations ?? []).filter((v) => v.tableId === selectedTable.id).map((v, idx) => (
              <div
                key={`${v.code}-${idx}`}
                className={`violation-item ${v.severity === 'hard' ? 'violation-hard' : 'violation-soft'}`}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '0.74rem', fontWeight: 700 }}>
                  <span>{v.severity === 'hard' ? 'Hard Conflict' : 'Relaxed Soft Rule'}</span>
                  <span>+{Math.round(v.penalty)} pts</span>
                </div>
                <div style={{ fontSize: '0.82rem' }}>{v.message}</div>
              </div>
            ))}

            {/* Guests seated here */}
            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
              <span style={{ fontSize: '0.78rem', fontWeight: 700, color: 'var(--ink-secondary)' }}>
                Seated Guests ({seatedIds.length})
              </span>
              {seatedIds.length === 0 ? (
                <div className="glass-subtle" style={{ padding: '14px', fontSize: '0.82rem', color: 'var(--ink-muted)' }}>
                  This table currently has no seated guests.
                </div>
              ) : (
                seatedIds.map((gid) => {
                  const g = guestMap.get(gid);
                  if (!g) return null;
                  const grp = g.groupId ? groupMap.get(g.groupId) : undefined;
                  const notes = separationNotes.get(gid) ?? [];
                  const isMoved = movedGuestIds.has(gid);
                  const isNew = newGuestIds.has(gid);

                  return (
                    <div
                      key={gid}
                      className="glass-subtle"
                      style={{
                        padding: '10px 12px',
                        borderColor: isMoved
                          ? 'rgba(16, 185, 129, 0.48)'
                          : isNew
                            ? 'rgba(217, 119, 6, 0.48)'
                            : undefined,
                      }}
                    >
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                          <span
                            className="family-dot"
                            style={{ backgroundColor: getGroupColor(g.groupId, groupMap), width: 9, height: 9 }}
                          />
                          <strong style={{ fontSize: '0.86rem' }}>{g.name}</strong>
                        </div>
                        <div style={{ display: 'flex', gap: '4px' }}>
                          {isNew && <span className="chip-mini-badge chip-badge-new">New RSVP</span>}
                          {!isNew && isMoved && <span className="chip-mini-badge chip-badge-moved">Moved here</span>}
                        </div>
                      </div>

                      <div style={{ marginTop: '6px', display: 'flex', flexWrap: 'wrap', gap: '5px', fontSize: '0.72rem', color: 'var(--ink-secondary)' }}>
                        {grp && <span className="tag tag-standard">{grp.name}</span>}
                        {g.requiresWheelchair && (
                          <span className="tag tag-accessible">
                            <Accessibility size={11} /> Wheelchair
                          </span>
                        )}
                        {(g.isSenior || g.avoidDraught) && (
                          <span className="tag tag-warm">
                            <Wind size={11} /> {g.isSenior ? 'Senior / Avoid Draught' : 'Avoid Draught'}
                          </span>
                        )}
                        {g.specialAssistance && (
                          <span className="tag tag-standard">{g.specialAssistance}</span>
                        )}
                        {g.notes && (
                          <span className="tag tag-standard">Note: {g.notes}</span>
                        )}
                        {g.preferredZone === 'warm' && (
                          <span className="tag tag-warm">
                            <Flame size={11} /> Prefers Warm
                          </span>
                        )}
                        {g.preferredZone === 'vip' && (
                          <span className="tag tag-vip">
                            <Crown size={11} /> Prefers VIP
                          </span>
                        )}
                      </div>

                      {notes.length > 0 && (
                        <div style={{ marginTop: '6px', display: 'flex', flexDirection: 'column', gap: '3px' }}>
                          {notes.map((n, i) => (
                            <div key={i} style={{ fontSize: '0.74rem', color: '#9f1239', display: 'flex', alignItems: 'center', gap: '5px' }}>
                              <Swords size={12} />
                              <span>{n}</span>
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  );
                })
              )}
            </div>
          </div>
        )}

        {/* TAB 2: HARD CONFLICTS & RELAXED SOFT CONSTRAINTS */}
        {(tab === 'conflicts' || tab === 'soft') && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
            <div>
              <div style={{ display: 'flex', alignItems: 'center', gap: '6px', marginBottom: '8px', fontSize: '0.8rem', fontWeight: 700, color: hardViolations.length > 0 ? 'var(--rose)' : 'var(--emerald)' }}>
                <AlertTriangle size={14} />
                <span>Hard Conflicts ({hardViolations.length})</span>
              </div>
              {hardViolations.length === 0 ? (
                <div className="glass-subtle" style={{ padding: '12px', fontSize: '0.82rem', color: '#065f46' }}>
                  Zero hard violations. Capacity, wheelchair accessibility, and must-separate pairs are all satisfied.
                </div>
              ) : (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                  {hardViolations.map((v, idx) => (
                    <div key={`h-${idx}`} className="violation-item violation-hard">
                      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '0.72rem', fontWeight: 700, color: '#9f1239' }}>
                        <span>{v.code}</span>
                        <span>+{Math.round(v.penalty)} penalty</span>
                      </div>
                      <div style={{ fontSize: '0.82rem' }}>{v.message}</div>
                      {v.tableId && (
                        <button
                          type="button"
                          className="preset-btn"
                          style={{ alignSelf: 'flex-start' }}
                          onClick={() => onSelectTable(v.tableId!)}
                        >
                          Inspect {tableMap.get(v.tableId)?.label ?? v.tableId}
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>

            <div>
              <div style={{ display: 'flex', alignItems: 'center', gap: '6px', marginBottom: '8px', fontSize: '0.8rem', fontWeight: 700, color: 'var(--amber)' }}>
                <SlidersHorizontal size={14} />
                <span>Relaxed Soft Constraints ({softViolations.length})</span>
              </div>
              {softViolations.length === 0 ? (
                <div className="glass-subtle" style={{ padding: '12px', fontSize: '0.82rem', color: 'var(--ink-secondary)' }}>
                  No soft preferences had to be relaxed in this solution.
                </div>
              ) : (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                  {softViolations.map((v, idx) => (
                    <div key={`s-${idx}`} className="violation-item violation-soft">
                      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '0.72rem', fontWeight: 700, color: '#92400e' }}>
                        <span>{v.code}</span>
                        <span>+{Math.round(v.penalty)} penalty</span>
                      </div>
                      <div style={{ fontSize: '0.82rem' }}>{v.message}</div>
                      {v.tableId && (
                        <button
                          type="button"
                          className="preset-btn"
                          style={{ alignSelf: 'flex-start' }}
                          onClick={() => onSelectTable(v.tableId!)}
                        >
                          Inspect {tableMap.get(v.tableId)?.label ?? v.tableId}
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}

        {/* TAB 3: MINIMAL DISRUPTION LOG */}
        {tab === 'disruption' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
            {!plan.disruption ? (
              <div className="glass-subtle" style={{ padding: '14px', fontSize: '0.82rem', color: 'var(--ink-secondary)' }}>
                No minimal-disruption re-solve has run on this plan yet. Use <strong>Add Last-Minute RSVP</strong> to see how the solver accommodates late arrivals while keeping existing tables intact.
              </div>
            ) : (
              <>
                <div className="glass-subtle" style={{ padding: '12px 14px', fontSize: '0.82rem' }}>
                  <div>
                    <strong>{plan.disruption.movedCount}</strong> of{' '}
                    <strong>{plan.disruption.previousSeated}</strong> previously seated guests moved (
                    <strong>{plan.disruption.churnPercent.toFixed(2)}%</strong> churn), plus{' '}
                    <strong>{plan.disruption.newlyAddedCount}</strong> new RSVP seated.
                  </div>
                </div>

                {(!plan.disruption.movedGuests || plan.disruption.movedGuests.length === 0) ? (
                  <div className="glass-subtle" style={{ padding: '14px', fontSize: '0.82rem', color: '#065f46' }}>
                    Zero previously seated guests were displaced! Every new guest fit into open seats while keeping all rules valid.
                  </div>
                ) : (
                  plan.disruption.movedGuests.map((mv) => {
                    const fromTbl = mv.fromTableId ? tableMap.get(mv.fromTableId)?.label ?? mv.fromTableId : 'Unseated';
                    const toTbl = tableMap.get(mv.toTableId)?.label ?? mv.toTableId;
                    return (
                      <div key={mv.guestId} className="violation-item" style={{ borderColor: 'rgba(16, 185, 129, 0.35)' }}>
                        <strong style={{ fontSize: '0.86rem' }}>{mv.guestName}</strong>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '6px', fontSize: '0.78rem', color: 'var(--ink-secondary)' }}>
                          <span>{fromTbl}</span>
                          <ArrowRight size={13} color="var(--emerald)" />
                          <strong style={{ color: '#065f46' }}>{toTbl}</strong>
                        </div>
                        {mv.reason && (
                          <span style={{ fontSize: '0.75rem', color: 'var(--ink-muted)' }}>{mv.reason}</span>
                        )}
                        <button
                          type="button"
                          className="preset-btn"
                          style={{ alignSelf: 'flex-start' }}
                          onClick={() => onSelectTable(mv.toTableId)}
                        >
                          Jump to {toTbl}
                        </button>
                      </div>
                    );
                  })
                )}
              </>
            )}
          </div>
        )}
      </aside>
    </div>
  );
}
