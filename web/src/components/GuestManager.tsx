import { useMemo, useState } from 'react';
import {
  Accessibility,
  ArrowRight,
  Crown,
  Edit3,
  FileUp,
  Flame,
  Plus,
  Search,
  Swords,
  Trash2,
  UserPlus,
  Users,
  Wind,
} from 'lucide-react';
import type { Group, Guest, SeatingPlan } from '../types/domain';
import type { ResolvedCSVImportItem } from '../utils/csv';
import { formatAgeLabel, formatZoneLabel, getGroupColor } from '../utils/palette';
import { CSVImportModal } from './CSVImportModal';
import { FamilyModal } from './FamilyModal';
import { GuestFormModal } from './GuestFormModal';

interface GuestManagerProps {
  plan: SeatingPlan;
  busy: boolean;
  onRenameEvent: (name: string) => Promise<void>;
  onSaveGuest: (guest: Omit<Guest, 'id'> & { id?: string }, newFamilyName?: string) => Promise<void>;
  onDeleteGuest: (guestId: string) => Promise<void>;
  onSaveGroup: (payload: {
    group: Omit<Group, 'id'> & { id?: string };
    members?: Array<Partial<Guest> & { name: string }>;
  }) => Promise<void>;
  onDeleteGroup: (groupId: string) => Promise<void>;
  onToggleGroupStrict: (group: Group) => Promise<void>;
  onImportCSV: (rows: ResolvedCSVImportItem[]) => Promise<void>;
  onNext: () => void;
}

export function GuestManager({
  plan,
  busy,
  onRenameEvent,
  onSaveGuest,
  onDeleteGuest,
  onSaveGroup,
  onDeleteGroup,
  onToggleGroupStrict,
  onImportCSV,
  onNext,
}: GuestManagerProps) {
  const [eventNameDraft, setEventNameDraft] = useState(plan.name);
  const [query, setQuery] = useState('');
  const [ageFilter, setAgeFilter] = useState<'all' | 'adult' | 'child' | 'senior'>('all');
  const [accessFilter, setAccessFilter] = useState<'all' | 'wheelchair' | 'draught'>('all');
  const [familyFilter, setFamilyFilter] = useState<string>('all');

  const [guestModalOpen, setGuestModalOpen] = useState(false);
  const [editingGuest, setEditingGuest] = useState<Guest | null>(null);
  const [familyModalOpen, setFamilyModalOpen] = useState(false);
  const [editingGroup, setEditingGroup] = useState<Group | null>(null);
  const [csvOpen, setCsvOpen] = useState(false);

  const groupMap = useMemo(() => new Map(plan.groups.map((g) => [g.id, g])), [plan.groups]);
  const guestNameMap = useMemo(() => new Map(plan.guests.map((g) => [g.id, g.name])), [plan.guests]);

  const familyCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const g of plan.guests) {
      if (g.groupId) counts.set(g.groupId, (counts.get(g.groupId) ?? 0) + 1);
    }
    return counts;
  }, [plan.guests]);

  const filteredGuests = useMemo(() => {
    const q = query.trim().toLowerCase();
    return plan.guests.filter((g) => {
      const age = g.ageCategory ?? (g.isSenior ? 'senior' : 'adult');
      if (ageFilter !== 'all' && age !== ageFilter) return false;
      if (accessFilter === 'wheelchair' && !g.requiresWheelchair) return false;
      if (accessFilter === 'draught' && !(g.avoidDraught || g.isSenior)) return false;
      if (familyFilter === 'solo' && g.groupId) return false;
      if (familyFilter !== 'all' && familyFilter !== 'solo' && g.groupId !== familyFilter) return false;
      if (!q) return true;
      const famName = g.groupId ? (groupMap.get(g.groupId)?.name ?? '') : '';
      return (
        g.name.toLowerCase().includes(q) ||
        famName.toLowerCase().includes(q) ||
        (g.notes ?? '').toLowerCase().includes(q) ||
        (g.specialAssistance ?? '').toLowerCase().includes(q)
      );
    });
  }, [plan.guests, query, ageFilter, accessFilter, familyFilter, groupMap]);

  const handleRenameSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = eventNameDraft.trim();
    if (trimmed && trimmed !== plan.name) {
      await onRenameEvent(trimmed);
    }
  };

  return (
    <section className="stage-stack">
      {/* Event Name Banner */}
      <div className="glass-card stage-header-card">
        <form className="event-name-form" onSubmit={handleRenameSubmit}>
          <div style={{ flex: 1, minWidth: 220 }}>
            <label className="form-label" htmlFor="event-name-editor">
              Event Name {plan.isDemo && <span className="tag tag-warm" style={{ marginLeft: 6 }}>Demo Data</span>}
            </label>
            <div style={{ display: 'flex', gap: '8px' }}>
              <input
                id="event-name-editor"
                type="text"
                className="text-input"
                value={eventNameDraft}
                onChange={(e) => setEventNameDraft(e.target.value)}
                onBlur={() => {
                  const trimmed = eventNameDraft.trim();
                  if (trimmed && trimmed !== plan.name) void onRenameEvent(trimmed);
                }}
              />
              {eventNameDraft.trim() !== plan.name && (
                <button type="submit" className="btn btn-glass" disabled={busy}>
                  Save Name
                </button>
              )}
            </div>
          </div>

          <div className="summary-pills">
            <span className="stat-pill">
              <Users size={14} /> <strong>{plan.guests.length}</strong> Registered Guest{plan.guests.length === 1 ? '' : 's'}
            </span>
            <span className="stat-pill">
              <Accessibility size={14} />{' '}
              <strong>{plan.guests.filter((g) => g.requiresWheelchair).length}</strong> Wheelchair
            </span>
            <span className="stat-pill">
              <Wind size={14} />{' '}
              <strong>{plan.guests.filter((g) => g.isSenior || g.ageCategory === 'senior').length}</strong> Senior
            </span>
          </div>
        </form>
      </div>

      {/* Families / Groups Card */}
      <div className="glass-card section-card">
        <div className="section-head">
          <div>
            <h2 className="section-title">Families &amp; Groups ({plan.groups.length})</h2>
            <p className="section-sub">
              Add whole households together and choose whether keeping each family together is a preference or strict rule.
            </p>
          </div>
          <button
            type="button"
            className="btn btn-glass"
            disabled={busy}
            onClick={() => {
              setEditingGroup(null);
              setFamilyModalOpen(true);
            }}
          >
            <Users size={15} />
            <span>Add Family / Group</span>
          </button>
        </div>

        {plan.groups.length === 0 ? (
          <div className="glass-subtle empty-inline">
            No families created yet. You can add families here or assign them while adding guests.
          </div>
        ) : (
          <div className="families-grid">
            {plan.groups.map((grp) => {
              const count = familyCounts.get(grp.id) ?? 0;
              return (
                <div key={grp.id} className="glass-subtle family-card">
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                      <span className="family-dot" style={{ backgroundColor: getGroupColor(grp.id, groupMap), width: 10, height: 10 }} />
                      <strong>{grp.name}</strong>
                    </div>
                    <div style={{ display: 'flex', gap: '4px' }}>
                      <button
                        type="button"
                        className="icon-btn"
                        style={{ width: 28, height: 28 }}
                        aria-label={`Edit family ${grp.name}`}
                        onClick={() => {
                          setEditingGroup(grp);
                          setFamilyModalOpen(true);
                        }}
                      >
                        <Edit3 size={13} />
                      </button>
                      <button
                        type="button"
                        className="icon-btn"
                        style={{ width: 28, height: 28 }}
                        aria-label={`Delete family ${grp.name}`}
                        disabled={busy}
                        onClick={() => void onDeleteGroup(grp.id)}
                      >
                        <Trash2 size={13} />
                      </button>
                    </div>
                  </div>
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: '6px', alignItems: 'center', marginTop: '8px' }}>
                    <span className="tag tag-standard">{count} member{count === 1 ? '' : 's'}</span>
                    {grp.side && <span className="tag tag-standard">{grp.side}</span>}
                    <button
                      type="button"
                      className={`tag tag-btn ${grp.strictTogether ? 'tag-hard' : 'tag-soft'}`}
                      disabled={busy}
                      onClick={() => void onToggleGroupStrict(grp)}
                      title="Toggle strict vs preferred family grouping"
                    >
                      {grp.strictTogether ? 'Hard: Must sit together' : 'Soft: Prefer together'}
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Guest Management Table */}
      <div className="glass-card section-card">
        <div className="section-head">
          <div>
            <h2 className="section-title">Guest Management ({plan.guests.length})</h2>
            <p className="section-sub">
              Register actual wedding guests with accessibility, comfort, relationship rules, and notes.
            </p>
          </div>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px' }}>
            <button type="button" className="btn btn-glass" disabled={busy} onClick={() => setCsvOpen(true)}>
              <FileUp size={15} />
              <span>Import CSV</span>
            </button>
            <button
              type="button"
              className="btn btn-primary"
              disabled={busy}
              onClick={() => {
                setEditingGuest(null);
                setGuestModalOpen(true);
              }}
            >
              <UserPlus size={15} />
              <span>Add Guest</span>
            </button>
          </div>
        </div>

        {/* Search & Filters */}
        <div className="toolbar-inline">
          <div className="search-box">
            <Search size={15} color="var(--ink-muted)" />
            <input
              type="text"
              placeholder="Search guests, families, or notes…"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
          </div>

          <div className="filter-pills">
            <select
              aria-label="Filter by family"
              className="text-input input-compact"
              value={familyFilter}
              onChange={(e) => setFamilyFilter(e.target.value)}
            >
              <option value="all">All families</option>
              <option value="solo">Solo guests</option>
              {plan.groups.map((grp) => (
                <option key={grp.id} value={grp.id}>
                  {grp.name}
                </option>
              ))}
            </select>
            <select
              aria-label="Filter by age"
              className="text-input input-compact"
              value={ageFilter}
              onChange={(e) => setAgeFilter(e.target.value as 'all' | 'adult' | 'child' | 'senior')}
            >
              <option value="all">All ages</option>
              <option value="adult">Adults</option>
              <option value="child">Children</option>
              <option value="senior">Seniors</option>
            </select>
            <select
              aria-label="Filter by accessibility"
              className="text-input input-compact"
              value={accessFilter}
              onChange={(e) => setAccessFilter(e.target.value as 'all' | 'wheelchair' | 'draught')}
            >
              <option value="all">All access</option>
              <option value="wheelchair">Wheelchair</option>
              <option value="draught">Avoid draught</option>
            </select>
          </div>
        </div>

        {plan.guests.length === 0 ? (
          <div className="glass-subtle empty-state-inline">
            <p style={{ margin: '0 0 12px', fontWeight: 600 }}>No guests added yet.</p>
            <p style={{ margin: '0 0 16px', fontSize: '0.84rem', color: 'var(--ink-secondary)' }}>
              Add individual guests, register an entire family, or import a CSV spreadsheet. No fake guests are ever auto-generated into your event.
            </p>
            <div style={{ display: 'flex', justifyContent: 'center', gap: '8px', flexWrap: 'wrap' }}>
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => {
                  setEditingGuest(null);
                  setGuestModalOpen(true);
                }}
              >
                <Plus size={15} />
                <span>Add First Guest</span>
              </button>
              <button type="button" className="btn btn-glass" onClick={() => setCsvOpen(true)}>
                <FileUp size={15} />
                <span>Import CSV</span>
              </button>
            </div>
          </div>
        ) : filteredGuests.length === 0 ? (
          <div className="glass-subtle empty-inline">No guests match your search/filter.</div>
        ) : (
          <div className="table-scroll-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Full Name</th>
                  <th>Family / Group</th>
                  <th>Age</th>
                  <th>Needs &amp; Comfort</th>
                  <th>Preferred Zone</th>
                  <th>Relationships &amp; Notes</th>
                  <th style={{ textAlign: 'right' }}>Actions</th>
                </tr>
              </thead>
              <tbody>
                {filteredGuests.map((g) => {
                  const grp = g.groupId ? groupMap.get(g.groupId) : undefined;
                  return (
                    <tr key={g.id}>
                      <td>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                          <span className="family-dot" style={{ backgroundColor: getGroupColor(g.groupId, groupMap) }} />
                          <strong>{g.name}</strong>
                        </div>
                      </td>
                      <td>{grp ? grp.name : <span style={{ color: 'var(--ink-muted)' }}>Solo</span>}</td>
                      <td>{formatAgeLabel(g.ageCategory, g.isSenior)}</td>
                      <td>
                        <div style={{ display: 'flex', flexWrap: 'wrap', gap: '4px' }}>
                          {g.requiresWheelchair && (
                            <span className="tag tag-accessible">
                              <Accessibility size={11} /> Wheelchair
                            </span>
                          )}
                          {(g.avoidDraught || g.isSenior) && (
                            <span className="tag tag-warm">
                              <Wind size={11} /> Avoid Draught
                            </span>
                          )}
                          {g.specialAssistance && (
                            <span className="tag tag-standard">{g.specialAssistance}</span>
                          )}
                          {!g.requiresWheelchair && !g.avoidDraught && !g.isSenior && !g.specialAssistance && (
                            <span style={{ color: 'var(--ink-muted)', fontSize: '0.78rem' }}>—</span>
                          )}
                        </div>
                      </td>
                      <td>
                        {g.preferredZone ? (
                          <span className={`tag ${g.preferredZone === 'vip' ? 'tag-vip' : g.preferredZone === 'warm' ? 'tag-warm' : 'tag-standard'}`}>
                            {g.preferredZone === 'vip' && <Crown size={11} />}
                            {g.preferredZone === 'warm' && <Flame size={11} />}
                            {formatZoneLabel(g.preferredZone)}
                          </span>
                        ) : (
                          <span style={{ color: 'var(--ink-muted)', fontSize: '0.78rem' }}>Any</span>
                        )}
                      </td>
                      <td>
                        <div style={{ display: 'flex', flexDirection: 'column', gap: '3px', fontSize: '0.75rem' }}>
                          {g.mustSitWith && g.mustSitWith.length > 0 && (
                            <span style={{ color: '#065f46' }}>
                              <Users size={11} style={{ verticalAlign: 'middle', marginRight: 4 }} />
                              With: {g.mustSitWith.map((id) => guestNameMap.get(id) ?? id).join(', ')}
                            </span>
                          )}
                          {g.mustSeparateFrom && g.mustSeparateFrom.length > 0 && (
                            <span style={{ color: '#9f1239' }}>
                              <Swords size={11} style={{ verticalAlign: 'middle', marginRight: 4 }} />
                              Apart: {g.mustSeparateFrom.map((id) => guestNameMap.get(id) ?? id).join(', ')}
                            </span>
                          )}
                          {g.notes && <span style={{ color: 'var(--ink-secondary)' }}>“{g.notes}”</span>}
                          {(!g.mustSitWith?.length && !g.mustSeparateFrom?.length && !g.notes) && (
                            <span style={{ color: 'var(--ink-muted)' }}>—</span>
                          )}
                        </div>
                      </td>
                      <td style={{ textAlign: 'right', whiteSpace: 'nowrap' }}>
                        <button
                          type="button"
                          className="icon-btn"
                          style={{ width: 28, height: 28, display: 'inline-grid', marginRight: 4 }}
                          aria-label={`Edit ${g.name}`}
                          onClick={() => {
                            setEditingGuest(g);
                            setGuestModalOpen(true);
                          }}
                        >
                          <Edit3 size={13} />
                        </button>
                        <button
                          type="button"
                          className="icon-btn"
                          style={{ width: 28, height: 28, display: 'inline-grid' }}
                          aria-label={`Delete ${g.name}`}
                          disabled={busy}
                          onClick={() => void onDeleteGuest(g.id)}
                        >
                          <Trash2 size={13} />
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <div className="stage-footer">
        <span style={{ fontSize: '0.82rem', color: 'var(--ink-secondary)' }}>
          Showing {filteredGuests.length} of {plan.guests.length} registered guest{plan.guests.length === 1 ? '' : 's'}
        </span>
        <button type="button" className="btn btn-primary" onClick={onNext}>
          <span>Continue to Table Setup</span>
          <ArrowRight size={15} />
        </button>
      </div>

      {guestModalOpen && (
        <GuestFormModal
          existingGuests={plan.guests}
          groups={plan.groups}
          initialGuest={editingGuest}
          submitting={busy}
          onClose={() => {
            setGuestModalOpen(false);
            setEditingGuest(null);
          }}
          onSave={async (guest, newFamilyName) => {
            await onSaveGuest(guest, newFamilyName);
            setGuestModalOpen(false);
            setEditingGuest(null);
          }}
        />
      )}

      {familyModalOpen && (
        <FamilyModal
          initialGroup={editingGroup}
          submitting={busy}
          onClose={() => {
            setFamilyModalOpen(false);
            setEditingGroup(null);
          }}
          onSave={async (payload) => {
            await onSaveGroup(payload);
            setFamilyModalOpen(false);
            setEditingGroup(null);
          }}
        />
      )}

      {csvOpen && (
        <CSVImportModal
          existingGuests={plan.guests}
          submitting={busy}
          onClose={() => setCsvOpen(false)}
          onConfirm={async (rows) => {
            await onImportCSV(rows);
            setCsvOpen(false);
          }}
        />
      )}
    </section>
  );
}
