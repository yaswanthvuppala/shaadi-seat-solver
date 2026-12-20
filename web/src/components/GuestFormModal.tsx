import { useMemo, useState } from 'react';
import { Accessibility, Flame, Crown, Save, Swords, Users, Wind, X, Search } from 'lucide-react';
import type { AgeCategory, Group, Guest, TableZone } from '../types/domain';

interface GuestFormModalProps {
  existingGuests: Guest[];
  groups: Group[];
  initialGuest?: Guest | null;
  submitting: boolean;
  onClose: () => void;
  onSave: (guest: Omit<Guest, 'id'> & { id?: string }, newFamilyName?: string) => void;
}

export function GuestFormModal({
  existingGuests,
  groups,
  initialGuest,
  submitting,
  onClose,
  onSave,
}: GuestFormModalProps) {
  const [name, setName] = useState(initialGuest?.name ?? '');
  const [groupId, setGroupId] = useState(initialGuest?.groupId ?? '');
  const [newFamilyName, setNewFamilyName] = useState('');
  const [ageCategory, setAgeCategory] = useState<AgeCategory>(
    initialGuest?.ageCategory ?? (initialGuest?.isSenior ? 'senior' : 'adult'),
  );
  const [requiresWheelchair, setRequiresWheelchair] = useState(
    initialGuest?.requiresWheelchair ?? false,
  );
  const [specialAssistance, setSpecialAssistance] = useState(
    initialGuest?.specialAssistance ?? '',
  );
  const [avoidDraught, setAvoidDraught] = useState(
    initialGuest?.avoidDraught ?? initialGuest?.isSenior ?? false,
  );
  const [preferredZone, setPreferredZone] = useState<TableZone | ''>(
    initialGuest?.preferredZone ?? '',
  );
  const [mustSitWith, setMustSitWith] = useState<string[]>(initialGuest?.mustSitWith ?? []);
  const [mustSeparateFrom, setMustSeparateFrom] = useState<string[]>(
    initialGuest?.mustSeparateFrom ?? [],
  );
  const [notes, setNotes] = useState(initialGuest?.notes ?? '');

  const [withQuery, setWithQuery] = useState('');
  const [sepQuery, setSepQuery] = useState('');
  const [localError, setLocalError] = useState<string | null>(null);

  const otherGuests = useMemo(
    () => existingGuests.filter((g) => g.id !== initialGuest?.id),
    [existingGuests, initialGuest?.id],
  );

  const filteredWith = useMemo(() => {
    const q = withQuery.trim().toLowerCase();
    return otherGuests.filter((g) => !q || g.name.toLowerCase().includes(q));
  }, [otherGuests, withQuery]);

  const filteredSep = useMemo(() => {
    const q = sepQuery.trim().toLowerCase();
    return otherGuests.filter((g) => !q || g.name.toLowerCase().includes(q));
  }, [otherGuests, sepQuery]);

  const toggleId = (list: string[], id: string, setter: (next: string[]) => void) => {
    if (list.includes(id)) setter(list.filter((x) => x !== id));
    else setter([...list, id]);
  };

  const handleAgeChange = (next: AgeCategory) => {
    setAgeCategory(next);
    if (next === 'senior' && !avoidDraught) {
      setAvoidDraught(true);
    }
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    setLocalError(null);
    const trimmed = name.trim();
    if (!trimmed) {
      setLocalError('Full name is required.');
      return;
    }
    const overlap = mustSitWith.find((id) => mustSeparateFrom.includes(id));
    if (overlap) {
      const g = existingGuests.find((x) => x.id === overlap);
      setLocalError(
        `${g?.name ?? overlap} cannot be in both "Must sit with" and "Must separate from".`,
      );
      return;
    }
    if (groupId === '__new__' && !newFamilyName.trim()) {
      setLocalError('Enter a family/group name or select No family.');
      return;
    }

    const payload: Omit<Guest, 'id'> & { id?: string } = {
      ...(initialGuest?.id ? { id: initialGuest.id } : {}),
      name: trimmed,
      groupId: groupId && groupId !== '__new__' ? groupId : undefined,
      ageCategory,
      isSenior: ageCategory === 'senior',
      requiresWheelchair,
      specialAssistance: specialAssistance.trim() || undefined,
      avoidDraught,
      preferredZone: preferredZone || undefined,
      pinnedTableId: initialGuest?.pinnedTableId,
      mustSitWith,
      mustSeparateFrom,
      notes: notes.trim() || undefined,
      tags: initialGuest?.tags,
    };

    onSave(payload, groupId === '__new__' ? newFamilyName.trim() : undefined);
  };

  return (
    <div
      className="backdrop-blur-overlay modal-center"
      role="dialog"
      aria-modal="true"
      aria-label={initialGuest ? 'Edit Guest' : 'Add Guest'}
    >
      <div className="glass-modal modal-wide">
        <div className="modal-header">
          <div>
            <h2 style={{ margin: 0, fontSize: '1.15rem', fontWeight: 700 }}>
              {initialGuest ? `Edit Guest · ${initialGuest.name}` : 'Add Guest'}
            </h2>
            <p style={{ margin: '4px 0 0', fontSize: '0.8rem', color: 'var(--ink-secondary)' }}>
              Enter real guest details, accessibility requirements, and seating relationships.
            </p>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close guest modal">
            <X size={16} />
          </button>
        </div>

        <form className="form-stack" onSubmit={handleSubmit}>
          <div className="form-grid-2">
            <div>
              <label className="form-label" htmlFor="guest-full-name">
                Full name *
              </label>
              <input
                id="guest-full-name"
                type="text"
                className="text-input"
                placeholder="e.g., Ramesh Kulkarni"
                value={name}
                onChange={(e) => setName(e.target.value)}
                autoFocus
              />
            </div>

            <div>
              <label className="form-label" htmlFor="guest-family-select">
                Family / group
              </label>
              <select
                id="guest-family-select"
                className="text-input"
                value={groupId}
                onChange={(e) => setGroupId(e.target.value)}
              >
                <option value="">No family (solo guest)</option>
                {groups.map((grp) => (
                  <option key={grp.id} value={grp.id}>
                    {grp.name}
                  </option>
                ))}
                <option value="__new__">+ Create new family/group…</option>
              </select>
            </div>
          </div>

          {groupId === '__new__' && (
            <div>
              <label className="form-label" htmlFor="guest-new-family">
                New family / group name *
              </label>
              <input
                id="guest-new-family"
                type="text"
                className="text-input"
                placeholder="e.g., Kulkarni Family"
                value={newFamilyName}
                onChange={(e) => setNewFamilyName(e.target.value)}
              />
            </div>
          )}

          <div className="form-grid-2">
            <div>
              <span className="form-label">Age category</span>
              <div className="filter-pills">
                {(['adult', 'child', 'senior'] as AgeCategory[]).map((cat) => (
                  <button
                    key={cat}
                    type="button"
                    className={`filter-pill ${ageCategory === cat ? 'filter-pill-active' : ''}`}
                    onClick={() => handleAgeChange(cat)}
                  >
                    {cat === 'adult' ? 'Adult' : cat === 'child' ? 'Child' : 'Senior'}
                  </button>
                ))}
              </div>
            </div>

            <div>
              <label className="form-label" htmlFor="guest-zone-select">
                Preferred zone
              </label>
              <select
                id="guest-zone-select"
                className="text-input"
                value={preferredZone}
                onChange={(e) => setPreferredZone(e.target.value as TableZone | '')}
              >
                <option value="">No preference</option>
                <option value="warm">Warm</option>
                <option value="vip">VIP</option>
                <option value="neutral">Neutral</option>
              </select>
            </div>
          </div>

          <div>
            <span className="form-label">Accessibility &amp; comfort</span>
            <div className="toggle-grid">
              <button
                type="button"
                aria-pressed={requiresWheelchair}
                className={`toggle-chip ${requiresWheelchair ? 'toggle-chip-active' : ''}`}
                onClick={() => setRequiresWheelchair((v) => !v)}
              >
                <Accessibility size={15} />
                <span>Wheelchair access (Hard)</span>
              </button>
              <button
                type="button"
                aria-pressed={avoidDraught}
                className={`toggle-chip ${avoidDraught ? 'toggle-chip-active' : ''}`}
                onClick={() => setAvoidDraught((v) => !v)}
              >
                <Wind size={15} />
                <span>Avoid draught (Soft)</span>
              </button>
              <button
                type="button"
                className={`toggle-chip ${preferredZone === 'warm' ? 'toggle-chip-active' : ''}`}
                onClick={() => setPreferredZone(preferredZone === 'warm' ? '' : 'warm')}
              >
                <Flame size={15} />
                <span>Quick: Prefer Warm</span>
              </button>
              <button
                type="button"
                className={`toggle-chip ${preferredZone === 'vip' ? 'toggle-chip-active' : ''}`}
                onClick={() => setPreferredZone(preferredZone === 'vip' ? '' : 'vip')}
              >
                <Crown size={15} />
                <span>Quick: Prefer VIP</span>
              </button>
            </div>
          </div>

          <div>
            <label className="form-label" htmlFor="guest-special-assist">
              Special assistance
            </label>
            <input
              id="guest-special-assist"
              type="text"
              className="text-input"
              placeholder="e.g., Needs wide aisle or caregiver seat nearby"
              value={specialAssistance}
              onChange={(e) => setSpecialAssistance(e.target.value)}
            />
          </div>

          {otherGuests.length > 0 && (
            <div className="form-grid-2">
              <div className="glass-subtle selector-box">
                <span className="form-label" style={{ display: 'flex', alignItems: 'center', gap: '5px' }}>
                  <Users size={13} color="var(--emerald)" />
                  Must sit with ({mustSitWith.length})
                </span>
                <div className="search-box search-box-compact">
                  <Search size={13} color="var(--ink-muted)" />
                  <input
                    type="text"
                    placeholder="Search guests…"
                    value={withQuery}
                    onChange={(e) => setWithQuery(e.target.value)}
                  />
                </div>
                <div className="selector-list">
                  {filteredWith.map((g) => {
                    const checked = mustSitWith.includes(g.id);
                    return (
                      <label key={g.id} className="selector-row">
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => {
                            toggleId(mustSitWith, g.id, setMustSitWith);
                            if (!checked && mustSeparateFrom.includes(g.id)) {
                              setMustSeparateFrom(mustSeparateFrom.filter((x) => x !== g.id));
                            }
                          }}
                        />
                        <span>{g.name}</span>
                      </label>
                    );
                  })}
                </div>
              </div>

              <div className="glass-subtle selector-box">
                <span className="form-label" style={{ display: 'flex', alignItems: 'center', gap: '5px', color: '#9f1239' }}>
                  <Swords size={13} color="var(--rose)" />
                  Must separate from ({mustSeparateFrom.length})
                </span>
                <div className="search-box search-box-compact">
                  <Search size={13} color="var(--ink-muted)" />
                  <input
                    type="text"
                    placeholder="Search guests…"
                    value={sepQuery}
                    onChange={(e) => setSepQuery(e.target.value)}
                  />
                </div>
                <div className="selector-list">
                  {filteredSep.map((g) => {
                    const checked = mustSeparateFrom.includes(g.id);
                    return (
                      <label key={g.id} className="selector-row">
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => {
                            toggleId(mustSeparateFrom, g.id, setMustSeparateFrom);
                            if (!checked && mustSitWith.includes(g.id)) {
                              setMustSitWith(mustSitWith.filter((x) => x !== g.id));
                            }
                          }}
                        />
                        <span>{g.name}</span>
                      </label>
                    );
                  })}
                </div>
              </div>
            </div>
          )}

          <div>
            <label className="form-label" htmlFor="guest-notes">
              Additional instructions
            </label>
            <textarea
              id="guest-notes"
              rows={2}
              className="text-input"
              placeholder='e.g., "Avoid draught; prefer warm zone; must sit with Suresh"'
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
            />
            <span className="field-hint">
              Supported phrases can be converted &amp; confirmed in Stage 3 (Seating Rules). Unsupported text is clearly flagged rather than ignored.
            </span>
          </div>

          {localError && (
            <div className="alert-banner alert-rose" role="alert" style={{ padding: '9px 12px' }}>
              <span>{localError}</span>
            </div>
          )}

          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '10px' }}>
            <button type="button" className="btn btn-glass" onClick={onClose} disabled={submitting}>
              Cancel
            </button>
            <button type="submit" className="btn btn-primary" disabled={submitting}>
              <Save size={15} />
              <span>{submitting ? 'Saving…' : initialGuest ? 'Save Changes' : 'Add Guest'}</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
