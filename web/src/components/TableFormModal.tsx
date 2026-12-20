import { useState } from 'react';
import { Accessibility, DoorOpen, Save, Wind, X } from 'lucide-react';
import type { Table, TableZone } from '../types/domain';

interface TableFormModalProps {
  initialTable?: Table | null;
  suggestedNumber: number;
  submitting: boolean;
  onClose: () => void;
  onSave: (table: Omit<Table, 'id'> & { id?: string }) => void;
}

export function TableFormModal({
  initialTable,
  suggestedNumber,
  submitting,
  onClose,
  onSave,
}: TableFormModalProps) {
  const [label, setLabel] = useState(initialTable?.label ?? `Table ${suggestedNumber}`);
  const [capacity, setCapacity] = useState(initialTable?.capacity ?? 8);
  const [zone, setZone] = useState<TableZone>(
    initialTable?.zone === 'standard' ? 'neutral' : initialTable?.zone ?? 'neutral',
  );
  const [wheelchairAccessible, setWheelchairAccessible] = useState(
    initialTable?.wheelchairAccessible ?? false,
  );
  const [nearDoor, setNearDoor] = useState(
    initialTable?.nearDoor ?? initialTable?.zone === 'near-door',
  );
  const [draughtExposed, setDraughtExposed] = useState(
    initialTable?.draughtExposed ?? initialTable?.nearDoorOrDraught ?? false,
  );
  const [propertiesText, setPropertiesText] = useState((initialTable?.properties ?? []).join(', '));
  const [notes, setNotes] = useState(initialTable?.notes ?? '');
  const [localError, setLocalError] = useState<string | null>(null);

  const handleZoneChange = (next: TableZone) => {
    setZone(next);
    if (next === 'near-door') {
      setNearDoor(true);
      setDraughtExposed(true);
    }
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    setLocalError(null);
    if (!label.trim()) {
      setLocalError('Table name or number is required.');
      return;
    }
    const cap = Number(capacity);
    if (!Number.isInteger(cap) || cap <= 0) {
      setLocalError('Seating capacity must be a positive whole number.');
      return;
    }
    const props = propertiesText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);

    onSave({
      ...(initialTable?.id ? { id: initialTable.id } : {}),
      label: label.trim(),
      capacity: cap,
      zone,
      wheelchairAccessible,
      nearDoor,
      draughtExposed,
      nearDoorOrDraught: nearDoor || draughtExposed || zone === 'near-door',
      properties: props.length > 0 ? props : undefined,
      notes: notes.trim() || undefined,
      sortOrder: initialTable?.sortOrder,
    });
  };

  return (
    <div className="backdrop-blur-overlay modal-center" role="dialog" aria-modal="true" aria-label={initialTable ? 'Edit Table' : 'Add Table'}>
      <div className="glass-modal">
        <div className="modal-header">
          <div>
            <h2 style={{ margin: 0, fontSize: '1.15rem', fontWeight: 700 }}>
              {initialTable ? `Edit Table · ${initialTable.label}` : 'Add Table'}
            </h2>
            <p style={{ margin: '4px 0 0', fontSize: '0.8rem', color: 'var(--ink-secondary)' }}>
              Define exact seats, accessibility, zone, and door/draught exposure for this table.
            </p>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close table modal">
            <X size={16} />
          </button>
        </div>

        <form className="form-stack" onSubmit={handleSubmit}>
          <div className="form-grid-2">
            <div>
              <label className="form-label" htmlFor="table-label-input">
                Table name / number *
              </label>
              <input
                id="table-label-input"
                type="text"
                className="text-input"
                placeholder="e.g., Table A"
                value={label}
                onChange={(e) => setLabel(e.target.value)}
                autoFocus
              />
            </div>

            <div>
              <label className="form-label" htmlFor="table-capacity-input">
                Seating capacity *
              </label>
              <input
                id="table-capacity-input"
                type="number"
                min={1}
                max={200}
                className="text-input"
                value={capacity}
                onChange={(e) => setCapacity(Number(e.target.value))}
              />
            </div>
          </div>

          <div>
            <label className="form-label" htmlFor="table-zone-select">
              Zone
            </label>
            <select
              id="table-zone-select"
              className="text-input"
              value={zone}
              onChange={(e) => handleZoneChange(e.target.value as TableZone)}
            >
              <option value="warm">Warm</option>
              <option value="neutral">Neutral</option>
              <option value="vip">VIP</option>
              <option value="near-door">Near Door</option>
            </select>
          </div>

          <div className="toggle-grid">
            <button
              type="button"
              aria-pressed={wheelchairAccessible}
              className={`toggle-chip ${wheelchairAccessible ? 'toggle-chip-active' : ''}`}
              onClick={() => setWheelchairAccessible((v) => !v)}
            >
              <Accessibility size={15} />
              <span>Wheelchair Accessible</span>
            </button>
            <button
              type="button"
              aria-pressed={nearDoor}
              className={`toggle-chip ${nearDoor ? 'toggle-chip-active' : ''}`}
              onClick={() => setNearDoor((v) => !v)}
            >
              <DoorOpen size={15} />
              <span>Near Door</span>
            </button>
            <button
              type="button"
              aria-pressed={draughtExposed}
              className={`toggle-chip ${draughtExposed ? 'toggle-chip-active' : ''}`}
              onClick={() => setDraughtExposed((v) => !v)}
            >
              <Wind size={15} />
              <span>Draught Exposed</span>
            </button>
          </div>

          <div>
            <label className="form-label" htmlFor="table-props-input">
              Additional properties (comma-separated)
            </label>
            <input
              id="table-props-input"
              type="text"
              className="text-input"
              placeholder="e.g., Near heater, Quiet corner, Round table"
              value={propertiesText}
              onChange={(e) => setPropertiesText(e.target.value)}
            />
          </div>

          <div>
            <label className="form-label" htmlFor="table-notes-input">
              Notes
            </label>
            <textarea
              id="table-notes-input"
              rows={2}
              className="text-input"
              placeholder="Optional venue details"
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
            />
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
              <span>{submitting ? 'Saving…' : initialTable ? 'Save Table' : 'Add Table'}</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
