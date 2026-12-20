import { FlaskConical, FolderPlus, Sparkles, Trash2 } from 'lucide-react';
import type { PlanSummary, SolveJob } from '../types/domain';

interface TopControlBarProps {
  plans: PlanSummary[];
  activePlanId: string | null;
  activePlanIsDemo?: boolean;
  activeVersion?: number;
  activeJob: SolveJob | null;
  lastDurationMs: number | null;
  busy: boolean;
  onSelectPlan: (planId: string) => void;
  onNewEvent: () => void;
  onOpenDemoModal: () => void;
  onDeleteActivePlan: () => void;
}

export function TopControlBar({
  plans,
  activePlanId,
  activePlanIsDemo,
  activeVersion,
  activeJob,
  lastDurationMs,
  busy,
  onSelectPlan,
  onNewEvent,
  onOpenDemoModal,
  onDeleteActivePlan,
}: TopControlBarProps) {
  const renderStatus = () => {
    if (activeJob && (activeJob.status === 'queued' || activeJob.status === 'running')) {
      return (
        <div className="status-pill status-solving" role="status" aria-live="polite">
          <span className="status-dot" />
          <span>Solving… {activeJob.progress}%</span>
        </div>
      );
    }
    if (activeJob && activeJob.status === 'failed') {
      return (
        <div
          className="status-pill status-failed"
          role="status"
          title={activeJob.errorMessage ?? 'Solve failed'}
        >
          <span className="status-dot" />
          <span>Failed</span>
        </div>
      );
    }
    if (lastDurationMs !== null) {
      return (
        <div className="status-pill status-completed" role="status">
          <span className="status-dot" />
          <span>Solved in {lastDurationMs} ms</span>
        </div>
      );
    }
    return (
      <div className="status-pill status-idle" role="status">
        <span className="status-dot" />
        <span>Ready</span>
      </div>
    );
  };

  return (
    <header className="glass-card top-bar">
      <div className="brand-cluster">
        <div className="brand-mark" aria-hidden="true">
          <Sparkles size={20} />
        </div>
        <div>
          <h1 className="brand-title">Shaadi Seating Solver</h1>
          <p className="brand-subtitle">
            <span>Constraint-Driven Real Guest Seating</span>
            {activeVersion !== undefined && (
              <span className="tag tag-standard">v{activeVersion}</span>
            )}
            {activePlanIsDemo && <span className="tag tag-warm">DEMO DATA</span>}
          </p>
        </div>
      </div>

      <div className="controls-row">
        {plans.length > 0 && (
          <div className="control-group">
            <div className="field-mini">
              <label htmlFor="plan-select">Active Event</label>
              <select
                id="plan-select"
                className="glass-select"
                value={activePlanId ?? ''}
                disabled={busy}
                onChange={(e) => onSelectPlan(e.target.value)}
              >
                {plans.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.isDemo ? '[Demo] ' : ''}{p.name} ({p.guestCount}g · v{p.version})
                  </option>
                ))}
              </select>
            </div>
            {activePlanId && (
              <button
                type="button"
                className="icon-btn"
                style={{ width: 28, height: 28 }}
                disabled={busy}
                onClick={onDeleteActivePlan}
                title="Delete active event"
                aria-label="Delete active event"
              >
                <Trash2 size={13} />
              </button>
            )}
          </div>
        )}

        <button type="button" className="btn btn-primary" disabled={busy} onClick={onNewEvent}>
          <FolderPlus size={15} />
          <span>New Event</span>
        </button>

        <button
          type="button"
          className="btn btn-glass"
          disabled={busy}
          onClick={onOpenDemoModal}
          title="Optionally load a separate demo event for presentations"
        >
          <FlaskConical size={15} />
          <span>Load Demo Data</span>
        </button>

        {renderStatus()}
      </div>
    </header>
  );
}
