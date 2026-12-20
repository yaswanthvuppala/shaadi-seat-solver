import { useState } from 'react';
import { ArrowLeft, AlertTriangle, Play, ShieldAlert, Sparkles } from 'lucide-react';
import type { SeatingPlan, SolveJob, SolveMode, ValidationReport } from '../types/domain';

interface GenerateStageProps {
  plan: SeatingPlan;
  validation: ValidationReport | null;
  activeJob: SolveJob | null;
  busy: boolean;
  onGenerate: (opts: { mode: SolveMode; timeBudgetMs: number }) => Promise<void>;
  onBack: () => void;
}

export function GenerateStage({
  plan,
  validation,
  activeJob,
  busy,
  onGenerate,
  onBack,
}: GenerateStageProps) {
  const hasExistingAssignments = Object.keys(plan.assignments ?? {}).length > 0;
  const [mode, setMode] = useState<SolveMode>(
    hasExistingAssignments ? 'minimal_disruption' : 'initial',
  );
  const [budgetMs, setBudgetMs] = useState<number>(plan.guests.length <= 80 ? 600 : 1500);

  const canRun = Boolean(validation?.canSolve) && !busy;
  const isSolving = Boolean(activeJob && (activeJob.status === 'queued' || activeJob.status === 'running'));

  return (
    <section className="stage-stack">
      <div className="glass-card section-card">
        <div className="section-head">
          <div>
            <h2 className="section-title">Generate Seating Plan</h2>
            <p className="section-sub">
              Runs the real Go constraint solver (Greedy construction + Simulated Annealing + local polish) on your exact guests, tables, and rules.
            </p>
          </div>
        </div>

        {!validation?.canSolve && (
          <div className="alert-banner alert-rose" role="alert" style={{ marginBottom: 16 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <ShieldAlert size={18} />
              <span>
                Generate Seating is locked until validation passes.{' '}
                {validation?.errors[0]?.message ?? 'Open Validation to resolve issues.'}
              </span>
            </div>
            <button type="button" className="preset-btn" onClick={onBack}>
              Go to Validation
            </button>
          </div>
        )}

        <div className="form-grid-2" style={{ marginBottom: 16 }}>
          <div className="glass-subtle" style={{ padding: 14 }}>
            <span className="form-label">Event Snapshot</span>
            <ul className="plain-list">
              <li>Event: <strong>{plan.name}</strong> {plan.isDemo && <span className="tag tag-warm">Demo</span>}</li>
              <li>Guests: <strong>{plan.guests.length}</strong></li>
              <li>Tables: <strong>{plan.tables.length}</strong> ({plan.tables.reduce((a, t) => a + t.capacity, 0)} seats)</li>
              <li>Active rules: <strong>{validation?.activeRuleCount ?? plan.constraints.length}</strong></li>
              <li>Wheelchair guests: <strong>{validation?.wheelchairGuests ?? 0}</strong></li>
            </ul>
          </div>

          <div className="glass-subtle" style={{ padding: 14, display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div>
              <span className="form-label">Solver mode</span>
              <div className="filter-pills">
                <button
                  type="button"
                  className={`filter-pill ${mode === 'initial' ? 'filter-pill-active' : ''}`}
                  onClick={() => setMode('initial')}
                >
                  Fresh Optimal Solve
                </button>
                <button
                  type="button"
                  disabled={!hasExistingAssignments}
                  className={`filter-pill ${mode === 'minimal_disruption' ? 'filter-pill-active' : ''}`}
                  onClick={() => setMode('minimal_disruption')}
                >
                  Minimal Disruption
                </button>
              </div>
              <span className="field-hint">
                {mode === 'minimal_disruption'
                  ? 'Keeps previously seated guests at their current tables whenever possible.'
                  : 'Optimizes the full event seating plan from scratch.'}
              </span>
            </div>

            <div>
              <label className="form-label" htmlFor="solver-budget-select">
                Optimization time budget
              </label>
              <select
                id="solver-budget-select"
                className="text-input"
                value={budgetMs}
                onChange={(e) => setBudgetMs(Number(e.target.value))}
              >
                <option value={600}>Fast (0.6s — ideal for under 100 guests)</option>
                <option value={1500}>Balanced (1.5s — recommended)</option>
                <option value={3000}>Deep Search (3.0s — complex constraints)</option>
              </select>
            </div>
          </div>
        </div>

        {isSolving && activeJob && (
          <div className="glass-subtle" style={{ padding: 14, marginBottom: 16 }} role="status" aria-live="polite">
            <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 8, fontSize: '0.84rem', fontWeight: 600 }}>
              <span style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                <Sparkles size={15} color="var(--accent-indigo)" /> Solving constraints &amp; optimizing seating…
              </span>
              <span>{activeJob.progress}%</span>
            </div>
            <div className="cap-bar-track" style={{ height: 8 }}>
              <div className="cap-bar-fill" style={{ width: `${activeJob.progress}%` }} />
            </div>
          </div>
        )}

        {activeJob?.status === 'failed' && (
          <div className="alert-banner alert-rose" role="alert" style={{ marginBottom: 16 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <AlertTriangle size={16} />
              <span>{activeJob.errorMessage || 'Solve job failed.'}</span>
            </div>
          </div>
        )}

        <div style={{ display: 'flex', justifyContent: 'center', paddingTop: 6 }}>
          <button
            type="button"
            className="btn btn-primary btn-lg"
            disabled={!canRun}
            onClick={() => void onGenerate({ mode, timeBudgetMs: budgetMs })}
          >
            <Play size={16} />
            <span>{isSolving ? 'Solving…' : 'Generate Seating'}</span>
          </button>
        </div>
      </div>

      <div className="stage-footer">
        <button type="button" className="btn btn-glass" onClick={onBack}>
          <ArrowLeft size={15} />
          <span>Back to Validation</span>
        </button>
      </div>
    </section>
  );
}
