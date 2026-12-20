import { useState } from 'react';
import { Plus, Save, Trash2, X } from 'lucide-react';
import type { AgeCategory, Group, Guest } from '../types/domain';

interface MemberDraft {
  key: string;
  name: string;
  ageCategory: AgeCategory;
  requiresWheelchair: boolean;
  avoidDraught: boolean;
}

interface FamilyModalProps {
  initialGroup?: Group | null;
  submitting: boolean;
  onClose: () => void;
  onSave: (payload: {
    group: Omit<Group, 'id'> & { id?: string };
    members?: Array<Partial<Guest> & { name: string }>;
  }) => void;
}

function makeKey(): string {
  return `m_${Math.random().toString(36).slice(2, 8)}`;
}

export function FamilyModal({ initialGroup, submitting, onClose, onSave }: FamilyModalProps) {
  const [name, setName] = useState(initialGroup?.name ?? '');
  const [side, setSide] = useState(initialGroup?.side ?? '');
  const [strictTogether, setStrictTogether] = useState(initialGroup?.strictTogether ?? false);
  const [members, setMembers] = useState<MemberDraft[]>(
    initialGroup
      ? []
      : [
          { key: makeKey(), name: '', ageCategory: 'adult', requiresWheelchair: false, avoidDraught: false },
          { key: makeKey(), name: '', ageCategory: 'adult', requiresWheelchair: false, avoidDraught: false },
        ],
  );
  const [localError, setLocalError] = useState<string | null>(null);

  const updateMember = (idx: number, patch: Partial<MemberDraft>) => {
    setMembers((prev) => prev.map((m, i) => (i === idx ? { ...m, ...patch } : m)));
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    setLocalError(null);
    if (!name.trim()) {
      setLocalError('Family/group name is required.');
      return;
    }
    const filledMembers = members.filter((m) => m.name.trim().length > 0);
    onSave({
      group: {
        ...(initialGroup?.id ? { id: initialGroup.id } : {}),
        name: name.trim(),
        side: side || undefined,
        priority: 1,
        strictTogether,
        color: initialGroup?.color,
      },
      members:
        filledMembers.length > 0
          ? filledMembers.map((m) => ({
              name: m.name.trim(),
              ageCategory: m.ageCategory,
              isSenior: m.ageCategory === 'senior',
              requiresWheelchair: m.requiresWheelchair,
              avoidDraught: m.avoidDraught || m.ageCategory === 'senior',
            }))
          : undefined,
    });
  };

  return (
    <div className="backdrop-blur-overlay modal-center" role="dialog" aria-modal="true" aria-label={initialGroup ? 'Edit Family' : 'Add Family or Group'}>
      <div className="glass-modal modal-wide">
        <div className="modal-header">
          <div>
            <h2 style={{ margin: 0, fontSize: '1.15rem', fontWeight: 700 }}>
              {initialGroup ? `Edit Family · ${initialGroup.name}` : 'Add Family / Group'}
            </h2>
            <p style={{ margin: '4px 0 0', fontSize: '0.8rem', color: 'var(--ink-secondary)' }}>
              Register a household or social circle together and choose soft preference or strict seating.
            </p>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close family modal">
            <X size={16} />
          </button>
        </div>

        <form className="form-stack" onSubmit={handleSubmit}>
          <div className="form-grid-2">
            <div>
              <label className="form-label" htmlFor="family-name-input">
                Family / group name *
              </label>
              <input
                id="family-name-input"
                type="text"
                className="text-input"
                placeholder="e.g., Iyer Family"
                value={name}
                onChange={(e) => setName(e.target.value)}
                autoFocus
              />
            </div>

            <div>
              <label className="form-label" htmlFor="family-side-select">
                Side (optional)
              </label>
              <select
                id="family-side-select"
                className="text-input"
                value={side}
                onChange={(e) => setSide(e.target.value)}
              >
                <option value="">Unspecified</option>
                <option value="bride">Bride side</option>
                <option value="groom">Groom side</option>
                <option value="mutual">Mutual friends</option>
              </select>
            </div>
          </div>

          <label className="glass-subtle checkbox-card">
            <input
              type="checkbox"
              checked={strictTogether}
              onChange={(e) => setStrictTogether(e.target.checked)}
            />
            <div>
              <div style={{ fontWeight: 700, fontSize: '0.84rem' }}>
                Strict requirement (Hard constraint)
              </div>
              <div style={{ fontSize: '0.76rem', color: 'var(--ink-secondary)' }}>
                When enabled, all members must share one table. If unchecked, keeping the family together is a soft preference.
              </div>
            </div>
          </label>

          {!initialGroup && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
              <span className="form-label" style={{ marginBottom: 0 }}>
                Family members (optional — add real names now or later)
              </span>
              {members.map((m, idx) => (
                <div key={m.key} className="glass-subtle member-inline-row">
                  <input
                    type="text"
                    className="text-input"
                    placeholder="Member full name"
                    value={m.name}
                    onChange={(e) => updateMember(idx, { name: e.target.value })}
                  />
                  <select
                    className="text-input"
                    style={{ maxWidth: 118 }}
                    value={m.ageCategory}
                    onChange={(e) =>
                      updateMember(idx, {
                        ageCategory: e.target.value as AgeCategory,
                        avoidDraught: e.target.value === 'senior' ? true : m.avoidDraught,
                      })
                    }
                  >
                    <option value="adult">Adult</option>
                    <option value="child">Child</option>
                    <option value="senior">Senior</option>
                  </select>
                  <label className="mini-check">
                    <input
                      type="checkbox"
                      checked={m.requiresWheelchair}
                      onChange={(e) => updateMember(idx, { requiresWheelchair: e.target.checked })}
                    />
                    <span>WC</span>
                  </label>
                  <label className="mini-check">
                    <input
                      type="checkbox"
                      checked={m.avoidDraught}
                      onChange={(e) => updateMember(idx, { avoidDraught: e.target.checked })}
                    />
                    <span>No draught</span>
                  </label>
                  {members.length > 1 && (
                    <button
                      type="button"
                      className="icon-btn"
                      style={{ width: 30, height: 30 }}
                      onClick={() => setMembers((prev) => prev.filter((_, i) => i !== idx))}
                      aria-label="Remove member row"
                    >
                      <Trash2 size={13} />
                    </button>
                  )}
                </div>
              ))}

              <button
                type="button"
                className="btn btn-glass"
                style={{ alignSelf: 'flex-start', padding: '6px 12px', fontSize: '0.78rem' }}
                onClick={() =>
                  setMembers((prev) => [
                    ...prev,
                    { key: makeKey(), name: '', ageCategory: 'adult', requiresWheelchair: false, avoidDraught: false },
                  ])
                }
              >
                <Plus size={14} />
                <span>Add member row</span>
              </button>
            </div>
          )}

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
              <span>{submitting ? 'Saving…' : initialGroup ? 'Save Family' : 'Create Family'}</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
