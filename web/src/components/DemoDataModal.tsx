import { useState } from 'react';
import { Sparkles, X } from 'lucide-react';

interface DemoDataModalProps {
  submitting: boolean;
  onClose: () => void;
  onLoad: (guestCount: number, tableCapacity: number) => void;
}

export function DemoDataModal({ submitting, onClose, onLoad }: DemoDataModalProps) {
  const [guestCount, setGuestCount] = useState(40);
  const [tableCapacity, setTableCapacity] = useState(8);

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const g = Math.max(1, Math.min(25000, Number(guestCount) || 40));
    const c = Math.max(2, Math.min(200, Number(tableCapacity) || 8));
    onLoad(g, c);
  };

  return (
    <div className="backdrop-blur-overlay modal-center" role="dialog" aria-modal="true" aria-label="Load Demo Data">
      <div className="glass-modal">
        <div className="modal-header">
          <div>
            <h2 style={{ margin: 0, fontSize: '1.15rem', fontWeight: 700 }}>
              Load Demo Data (Hackathon Mode)
            </h2>
            <p style={{ margin: '4px 0 0', fontSize: '0.8rem', color: 'var(--ink-secondary)' }}>
              Creates a <strong>separate</strong> synthetic event flagged as Demo Data. Never modifies or replaces your real events.
            </p>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close demo modal">
            <X size={16} />
          </button>
        </div>

        <form className="form-stack" onSubmit={handleSubmit}>
          <div className="form-grid-2">
            <div>
              <label className="form-label" htmlFor="demo-guests">Demo Guest Count</label>
              <input
                id="demo-guests"
                type="number"
                min={1}
                max={25000}
                className="text-input"
                value={guestCount}
                onChange={(e) => setGuestCount(Number(e.target.value))}
              />
            </div>
            <div>
              <label className="form-label" htmlFor="demo-cap">Seats per Table</label>
              <input
                id="demo-cap"
                type="number"
                min={2}
                max={200}
                className="text-input"
                value={tableCapacity}
                onChange={(e) => setTableCapacity(Number(e.target.value))}
              />
            </div>
          </div>

          <div className="filter-pills">
            {[
              { g: 24, c: 6, label: 'Small (24 guests)' },
              { g: 40, c: 8, label: 'Classic (40 guests)' },
              { g: 400, c: 8, label: 'Large (400 guests)' },
              { g: 1500, c: 10, label: 'Stress (1,500 guests)' },
            ].map((p) => (
              <button
                key={p.g}
                type="button"
                className="preset-btn"
                onClick={() => {
                  setGuestCount(p.g);
                  setTableCapacity(p.c);
                }}
              >
                {p.label}
              </button>
            ))}
          </div>

          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
            <button type="button" className="btn btn-glass" onClick={onClose} disabled={submitting}>
              Cancel
            </button>
            <button type="submit" className="btn btn-amber" disabled={submitting}>
              <Sparkles size={15} />
              <span>{submitting ? 'Creating Demo…' : 'Create & Solve Demo Event'}</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
