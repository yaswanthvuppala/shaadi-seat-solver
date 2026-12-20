import { useMemo, useState } from 'react';
import {
  Accessibility,
  ArrowLeft,
  ArrowRight,
  Crown,
  DoorOpen,
  Edit3,
  Flame,
  Plus,
  Table2,
  Trash2,
  Wind,
} from 'lucide-react';
import type { SeatingPlan, Table } from '../types/domain';
import { formatZoneLabel } from '../utils/palette';
import { TableFormModal } from './TableFormModal';

interface TableManagerProps {
  plan: SeatingPlan;
  busy: boolean;
  onSaveTable: (table: Omit<Table, 'id'> & { id?: string }) => Promise<void>;
  onDeleteTable: (tableId: string) => Promise<void>;
  onBack: () => void;
  onNext: () => void;
}

export function TableManager({
  plan,
  busy,
  onSaveTable,
  onDeleteTable,
  onBack,
  onNext,
}: TableManagerProps) {
  const [modalOpen, setModalOpen] = useState(false);
  const [editingTable, setEditingTable] = useState<Table | null>(null);

  const summary = useMemo(() => {
    let totalSeats = 0;
    let accessibleSeats = 0;
    let accessibleTables = 0;
    let draughtFreeSeats = 0;
    let warmSeats = 0;
    let vipSeats = 0;
    for (const t of plan.tables) {
      totalSeats += t.capacity;
      if (t.wheelchairAccessible) {
        accessibleTables++;
        accessibleSeats += t.capacity;
      }
      const draught = t.nearDoorOrDraught || t.nearDoor || t.draughtExposed || t.zone === 'near-door';
      if (!draught) draughtFreeSeats += t.capacity;
      if (t.zone === 'warm') warmSeats += t.capacity;
      if (t.zone === 'vip') vipSeats += t.capacity;
    }
    return { totalSeats, accessibleSeats, accessibleTables, draughtFreeSeats, warmSeats, vipSeats };
  }, [plan.tables]);

  const orderedTables = useMemo(
    () => [...plan.tables].sort((a, b) => (a.sortOrder ?? 0) - (b.sortOrder ?? 0)),
    [plan.tables],
  );

  return (
    <section className="stage-stack">
      <div className="glass-card section-card">
        <div className="section-head">
          <div>
            <h2 className="section-title">Table Setup ({plan.tables.length} tables · {summary.totalSeats} seats)</h2>
            <p className="section-sub">
              Configure every physical table individually. Each table keeps its own capacity, accessibility, zone, and draught exposure.
            </p>
          </div>
          <button
            type="button"
            className="btn btn-primary"
            disabled={busy}
            onClick={() => {
              setEditingTable(null);
              setModalOpen(true);
            }}
          >
            <Plus size={15} />
            <span>Add Table</span>
          </button>
        </div>

        <div className="summary-pills" style={{ marginBottom: '14px' }}>
          <span className="stat-pill">
            <Table2 size={14} /> <strong>{plan.tables.length}</strong> tables / <strong>{summary.totalSeats}</strong> seats
          </span>
          <span className={`stat-pill ${summary.totalSeats < plan.guests.length ? 'stat-pill-danger' : ''}`}>
            Guests: <strong>{plan.guests.length}</strong> ({summary.totalSeats - plan.guests.length >= 0 ? `+${summary.totalSeats - plan.guests.length} spare` : `${summary.totalSeats - plan.guests.length} short`})
          </span>
          <span className="stat-pill">
            <Accessibility size={14} /> <strong>{summary.accessibleTables}</strong> accessible ({summary.accessibleSeats} seats)
          </span>
          <span className="stat-pill">
            <Wind size={14} /> <strong>{summary.draughtFreeSeats}</strong> draught-free seats
          </span>
          <span className="stat-pill">
            <Flame size={14} /> Warm: <strong>{summary.warmSeats}</strong>
          </span>
          <span className="stat-pill">
            <Crown size={14} /> VIP: <strong>{summary.vipSeats}</strong>
          </span>
        </div>

        {orderedTables.length === 0 ? (
          <div className="glass-subtle empty-state-inline">
            <p style={{ margin: '0 0 12px', fontWeight: 600 }}>No tables configured yet.</p>
            <p style={{ margin: '0 0 16px', fontSize: '0.84rem', color: 'var(--ink-secondary)' }}>
              Define the actual wedding tables and mark which ones are wheelchair accessible, warm, VIP, or near a door/draught.
            </p>
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => {
                setEditingTable(null);
                setModalOpen(true);
              }}
            >
              <Plus size={15} />
              <span>Add First Table</span>
            </button>
          </div>
        ) : (
          <div className="tables-grid">
            {orderedTables.map((t) => {
              const draught = t.nearDoorOrDraught || t.nearDoor || t.draughtExposed || t.zone === 'near-door';
              const zoneClass =
                t.zone === 'vip'
                  ? 'tag-vip'
                  : t.zone === 'warm'
                    ? 'tag-warm'
                    : t.zone === 'near-door'
                      ? 'tag-draught'
                      : 'tag-standard';
              return (
                <article key={t.id} className="glass-subtle config-table-card">
                  <div className="table-card-header">
                    <div>
                      <h3 className="table-title">{t.label}</h3>
                      <div style={{ fontSize: '0.78rem', color: 'var(--ink-secondary)', marginTop: 2 }}>
                        Capacity: <strong>{t.capacity} seat{t.capacity === 1 ? '' : 's'}</strong>
                      </div>
                    </div>
                    <div style={{ display: 'flex', gap: '4px' }}>
                      <button
                        type="button"
                        className="icon-btn"
                        style={{ width: 28, height: 28 }}
                        aria-label={`Edit ${t.label}`}
                        onClick={() => {
                          setEditingTable(t);
                          setModalOpen(true);
                        }}
                      >
                        <Edit3 size={13} />
                      </button>
                      <button
                        type="button"
                        className="icon-btn"
                        style={{ width: 28, height: 28 }}
                        aria-label={`Delete ${t.label}`}
                        disabled={busy}
                        onClick={() => void onDeleteTable(t.id)}
                      >
                        <Trash2 size={13} />
                      </button>
                    </div>
                  </div>

                  <div className="table-tags" style={{ marginTop: 8 }}>
                    <span className={`tag ${zoneClass}`}>
                      {t.zone === 'vip' && <Crown size={11} />}
                      {t.zone === 'warm' && <Flame size={11} />}
                      Zone: {formatZoneLabel(t.zone)}
                    </span>
                    <span className={`tag ${t.wheelchairAccessible ? 'tag-accessible' : 'tag-standard'}`}>
                      <Accessibility size={11} />
                      {t.wheelchairAccessible ? 'Accessible: Yes' : 'Accessible: No'}
                    </span>
                    {t.nearDoor && (
                      <span className="tag tag-draught">
                        <DoorOpen size={11} /> Near Door
                      </span>
                    )}
                    {draught && (
                      <span className="tag tag-draught">
                        <Wind size={11} /> Draught Exposed
                      </span>
                    )}
                  </div>

                  {(t.properties?.length || t.notes) && (
                    <div style={{ marginTop: 8, fontSize: '0.76rem', color: 'var(--ink-secondary)', display: 'flex', flexDirection: 'column', gap: 4 }}>
                      {t.properties && t.properties.length > 0 && (
                        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4 }}>
                          {t.properties.map((p, i) => (
                            <span key={i} className="tag tag-standard">{p}</span>
                          ))}
                        </div>
                      )}
                      {t.notes && <span>{t.notes}</span>}
                    </div>
                  )}
                </article>
              );
            })}
          </div>
        )}
      </div>

      <div className="stage-footer">
        <button type="button" className="btn btn-glass" onClick={onBack}>
          <ArrowLeft size={15} />
          <span>Back to Event Setup</span>
        </button>
        <button type="button" className="btn btn-primary" onClick={onNext}>
          <span>Continue to Seating Rules</span>
          <ArrowRight size={15} />
        </button>
      </div>

      {modalOpen && (
        <TableFormModal
          initialTable={editingTable}
          suggestedNumber={plan.tables.length + 1}
          submitting={busy}
          onClose={() => {
            setModalOpen(false);
            setEditingTable(null);
          }}
          onSave={async (tbl) => {
            await onSaveTable(tbl);
            setModalOpen(false);
            setEditingTable(null);
          }}
        />
      )}
    </section>
  );
}
