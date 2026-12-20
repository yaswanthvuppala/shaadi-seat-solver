import { useMemo, useState } from 'react';
import { Accessibility, Flame, Plus, Swords, Trash2, UserPlus, Wind, X } from 'lucide-react';
import type { AgeCategory, Constraint, Group, Guest, SeatingPlan, TableZone } from '../types/domain';

interface DraftMember {
  id: string;
  name: string;
  ageCategory: AgeCategory;
  requiresWheelchair: boolean;
  specialAssistance: string;
  avoidDraught: boolean;
  preferredZone: TableZone | '';
  notes: string;
}

interface AddRSVPModalProps {
  plan: SeatingPlan;
  submitting: boolean;
  onClose: () => void;
  onSubmit: (payload: {
    guests: Guest[];
    groups?: Group[];
    constraints?: Constraint[];
  }) => void;
}

function makeClientGuestId(): string {
  return `gst_rsvp_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 6)}`;
}

export function AddRSVPModal({ plan, submitting, onClose, onSubmit }: AddRSVPModalProps) {
  const [members, setMembers] = useState<DraftMember[]>([
    {
      id: makeClientGuestId(),
      name: '',
      ageCategory: 'adult',
      requiresWheelchair: false,
      specialAssistance: '',
      avoidDraught: false,
      preferredZone: '',
      notes: '',
    },
  ]);

  const [familyMode, setFamilyMode] = useState<'none' | 'existing' | 'new'>('none');
  const [existingGroupId, setExistingGroupId] = useState<string>(plan.groups[0]?.id ?? '');
  const [newFamilyName, setNewFamilyName] = useState('');

  const [enableConflict, setEnableConflict] = useState(false);
  const [conflictTargetId, setConflictTargetId] = useState<string>(plan.guests[0]?.id ?? '');
  const [conflictReason, setConflictReason] = useState('Must stay seated apart');
  const [guestSearch, setGuestSearch] = useState('');
  const [localError, setLocalError] = useState<string | null>(null);

  const filteredExistingGuests = useMemo(() => {
    const q = guestSearch.trim().toLowerCase();
    const list = q
      ? plan.guests.filter((g) => g.name.toLowerCase().includes(q))
      : plan.guests;
    return list.slice(0, 80);
  }, [plan.guests, guestSearch]);

  const updateMember = (idx: number, patch: Partial<DraftMember>) => {
    setMembers((prev) => prev.map((m, i) => (i === idx ? { ...m, ...patch } : m)));
  };

  const addMember = () => {
    setMembers((prev) => [
      ...prev,
      {
        id: makeClientGuestId(),
        name: '',
        ageCategory: 'adult',
        requiresWheelchair: false,
        specialAssistance: '',
        avoidDraught: false,
        preferredZone: '',
        notes: '',
      },
    ]);
    if (familyMode === 'none') {
      setFamilyMode('new');
    }
  };

  const removeMember = (idx: number) => {
    setMembers((prev) => prev.filter((_, i) => i !== idx));
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    setLocalError(null);

    const cleaned = members.map((m) => ({ ...m, name: m.name.trim() }));
    if (cleaned.some((m) => !m.name)) {
      setLocalError('Please enter a name for every RSVP guest.');
      return;
    }
    if (familyMode === 'new' && !newFamilyName.trim()) {
      setLocalError('Please enter a family/party name or switch to Solo / Existing Family.');
      return;
    }
    if (enableConflict && !conflictTargetId) {
      setLocalError('Please pick a guest to separate from.');
      return;
    }

    let resolvedGroupId: string | undefined;
    let newGroups: Group[] | undefined;

    if (familyMode === 'existing' && existingGroupId) {
      resolvedGroupId = existingGroupId;
    } else if (familyMode === 'new') {
      resolvedGroupId = `grp_rsvp_${Date.now().toString(36)}`;
      newGroups = [
        {
          id: resolvedGroupId,
          name: newFamilyName.trim(),
          priority: 1,
        },
      ];
    }

    const guests: Guest[] = cleaned.map((m) => ({
      id: m.id,
      name: m.name,
      groupId: resolvedGroupId,
      ageCategory: m.ageCategory,
      isSenior: m.ageCategory === 'senior',
      requiresWheelchair: m.requiresWheelchair,
      specialAssistance: m.specialAssistance.trim() || undefined,
      avoidDraught: m.avoidDraught || m.ageCategory === 'senior',
      preferredZone: m.preferredZone || undefined,
      notes: m.notes.trim() || undefined,
    }));

    const constraints: Constraint[] = [];
    for (const m of cleaned) {
      if (m.avoidDraught) {
        constraints.push({
          type: 'avoid_draught',
          severity: 'soft',
          guestIds: [m.id],
          reason: 'Requested table away from door/draught',
          active: true,
        });
      }
      if (m.preferredZone) {
        constraints.push({
          type: 'prefer_zone',
          severity: 'soft',
          guestIds: [m.id],
          zone: m.preferredZone,
          reason: `Preferred ${m.preferredZone} seating zone`,
          active: true,
        });
      }
    }

    if (enableConflict && conflictTargetId) {
      constraints.push({
        type: 'must_separate',
        severity: 'hard',
        guestIds: [cleaned[0].id, conflictTargetId],
        reason: conflictReason.trim() || 'Last-minute conflict rule',
        active: true,
      });
    }

    onSubmit({
      guests,
      groups: newGroups,
      constraints: constraints.length > 0 ? constraints : undefined,
    });
  };

  return (
    <div className="backdrop-blur-overlay modal-center" role="dialog" aria-modal="true" aria-label="Add Last-Minute RSVP">
      <div className="glass-modal">
        <div className="modal-header">
          <div>
            <h2 style={{ margin: 0, fontSize: '1.15rem', fontWeight: 700 }}>
              Add Last-Minute RSVP
            </h2>
            <p style={{ margin: '4px 0 0', fontSize: '0.8rem', color: 'var(--ink-secondary)' }}>
              Triggers minimal-disruption re-solving against <strong>v{plan.version}</strong> without reshuffling seated guests.
            </p>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close modal">
            <X size={16} />
          </button>
        </div>

        <form className="form-stack" onSubmit={handleSubmit}>
          {/* Family / Party assignment */}
          <div className="glass-subtle" style={{ padding: '12px' }}>
            <span className="form-label">Family / Party Grouping</span>
            <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap', marginBottom: familyMode === 'none' ? 0 : '10px' }}>
              {[
                { key: 'none', label: 'Solo / Independent' },
                { key: 'existing', label: 'Join Existing Family', disabled: plan.groups.length === 0 },
                { key: 'new', label: 'New Family / Party' },
              ].map((opt) => (
                <button
                  key={opt.key}
                  type="button"
                  disabled={opt.disabled}
                  className={`filter-pill ${familyMode === opt.key ? 'filter-pill-active' : ''}`}
                  onClick={() => setFamilyMode(opt.key as 'none' | 'existing' | 'new')}
                >
                  {opt.label}
                </button>
              ))}
            </div>

            {familyMode === 'existing' && (
              <select
                className="text-input"
                value={existingGroupId}
                onChange={(e) => setExistingGroupId(e.target.value)}
              >
                {plan.groups.map((grp) => (
                  <option key={grp.id} value={grp.id}>
                    {grp.name}
                  </option>
                ))}
              </select>
            )}

            {familyMode === 'new' && (
              <input
                type="text"
                className="text-input"
                placeholder="e.g., Malhotra Cousins"
                value={newFamilyName}
                onChange={(e) => setNewFamilyName(e.target.value)}
              />
            )}
          </div>

          {/* Guest Members */}
          <div style={{ display: 'flex', flexDirection: 'column', gap: '10px' }}>
            {members.map((m, idx) => (
              <div key={m.id} className="glass-subtle" style={{ padding: '12px' }}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: '8px' }}>
                  <span style={{ fontSize: '0.78rem', fontWeight: 700, color: 'var(--ink-secondary)' }}>
                    Guest #{idx + 1}
                  </span>
                  {members.length > 1 && (
                    <button
                      type="button"
                      className="icon-btn"
                      style={{ width: 28, height: 28 }}
                      onClick={() => removeMember(idx)}
                      aria-label="Remove guest"
                    >
                      <Trash2 size={13} />
                    </button>
                  )}
                </div>

                <div className="form-grid-2" style={{ marginBottom: '10px' }}>
                  <input
                    type="text"
                    className="text-input"
                    placeholder="Guest full name"
                    value={m.name}
                    onChange={(e) => updateMember(idx, { name: e.target.value })}
                    autoFocus={idx === 0}
                  />
                  <select
                    aria-label={`Age category for RSVP ${idx + 1}`}
                    className="text-input"
                    value={m.ageCategory}
                    onChange={(e) => {
                      const cat = e.target.value as AgeCategory;
                      updateMember(idx, {
                        ageCategory: cat,
                        avoidDraught: cat === 'senior' ? true : m.avoidDraught,
                      });
                    }}
                  >
                    <option value="adult">Adult</option>
                    <option value="child">Child</option>
                    <option value="senior">Senior</option>
                  </select>
                </div>

                <div className="toggle-grid">
                  <button
                    type="button"
                    className={`toggle-chip ${m.requiresWheelchair ? 'toggle-chip-active' : ''}`}
                    onClick={() => updateMember(idx, { requiresWheelchair: !m.requiresWheelchair })}
                  >
                    <Accessibility size={15} />
                    <span>Wheelchair Access</span>
                  </button>

                  <button
                    type="button"
                    className={`toggle-chip ${m.avoidDraught ? 'toggle-chip-active' : ''}`}
                    onClick={() => updateMember(idx, { avoidDraught: !m.avoidDraught })}
                  >
                    <Wind size={15} />
                    <span>Avoid Draught</span>
                  </button>

                  <button
                    type="button"
                    className={`toggle-chip ${m.preferredZone === 'warm' ? 'toggle-chip-active' : ''}`}
                    onClick={() =>
                      updateMember(idx, {
                        preferredZone: m.preferredZone === 'warm' ? '' : 'warm',
                      })
                    }
                  >
                    <Flame size={15} />
                    <span>Prefer Warm Zone</span>
                  </button>

                  {idx === 0 && (
                    <button
                      type="button"
                      className={`toggle-chip ${enableConflict ? 'toggle-chip-active' : ''}`}
                      onClick={() => setEnableConflict((v) => !v)}
                    >
                      <Swords size={15} />
                      <span>Must-Separate Rule</span>
                    </button>
                  )}
                </div>
              </div>
            ))}

            <button
              type="button"
              className="btn btn-glass"
              style={{ alignSelf: 'flex-start', padding: '6px 12px', fontSize: '0.78rem' }}
              onClick={addMember}
            >
              <Plus size={14} />
              <span>Add another family member</span>
            </button>
          </div>

          {/* Must-Separate picker */}
          {enableConflict && (
            <div className="glass-subtle" style={{ padding: '12px', borderColor: 'rgba(225, 29, 72, 0.28)' }}>
              <span className="form-label" style={{ color: '#9f1239' }}>
                Hard Conflict: Keep Guest #1 Separate From
              </span>
              <input
                type="text"
                className="text-input"
                placeholder="Filter existing guests by name…"
                value={guestSearch}
                onChange={(e) => {
                  const val = e.target.value;
                  setGuestSearch(val);
                  const firstMatch = plan.guests.find((g) =>
                    g.name.toLowerCase().includes(val.trim().toLowerCase()),
                  );
                  if (firstMatch) setConflictTargetId(firstMatch.id);
                }}
                style={{ marginBottom: '8px' }}
              />
              <select
                className="text-input"
                value={conflictTargetId}
                onChange={(e) => setConflictTargetId(e.target.value)}
                style={{ marginBottom: '8px' }}
              >
                {filteredExistingGuests.map((g) => (
                  <option key={g.id} value={g.id}>
                    {g.name} ({plan.tables.find((t) => t.id === plan.assignments?.[g.id])?.label ?? 'Unseated'})
                  </option>
                ))}
              </select>
              <input
                type="text"
                className="text-input"
                placeholder="Reason (e.g., Family feud / Ex-partners)"
                value={conflictReason}
                onChange={(e) => setConflictReason(e.target.value)}
              />
            </div>
          )}

          {localError && (
            <div className="alert-banner alert-rose" style={{ padding: '9px 12px' }}>
              <span>{localError}</span>
            </div>
          )}

          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '10px', marginTop: '4px' }}>
            <button type="button" className="btn btn-glass" onClick={onClose} disabled={submitting}>
              Cancel
            </button>
            <button type="submit" className="btn btn-amber" disabled={submitting}>
              <UserPlus size={15} />
              <span>{submitting ? 'Submitting…' : 'Seat with Minimal Disruption'}</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
