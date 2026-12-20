import {
  Accessibility,
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  CheckCircle2,
  RefreshCw,
  ShieldAlert,
  Table2,
  Users,
  Wind,
} from 'lucide-react';
import type { ValidationReport } from '../types/domain';
import type { WorkflowStage } from './StageStepper';

interface ValidationStageProps {
  report: ValidationReport | null;
  loading: boolean;
  onRefresh: () => Promise<void>;
  onJumpToStage: (stage: WorkflowStage) => void;
  onNext: () => void;
}

export function ValidationStage({
  report,
  loading,
  onRefresh,
  onJumpToStage,
  onNext,
}: ValidationStageProps) {
  const categoryStage = (cat: string): WorkflowStage => {
    if (cat === 'accessibility' || cat === 'capacity') return 'tables';
    if (cat === 'conflict' || cat === 'note') return 'rules';
    return 'event';
  };

  return (
    <section className="stage-stack">
      <div className="glass-card section-card">
        <div className="section-head">
          <div>
            <h2 className="section-title">Pre-Solve Validation &amp; Feasibility Check</h2>
            <p className="section-sub">
              Verifies total capacity, wheelchair compatibility, invalid references, and hard-constraint contradictions before invoking the solver.
            </p>
          </div>
          <button type="button" className="btn btn-glass" disabled={loading} onClick={() => void onRefresh()}>
            <RefreshCw size={15} />
            <span>{loading ? 'Checking…' : 'Re-validate'}</span>
          </button>
        </div>

        {!report ? (
          <div className="glass-subtle empty-inline">
            {loading ? 'Validating event configuration against backend rules…' : 'Click Re-validate to inspect feasibility.'}
          </div>
        ) : (
          <>
            <div className="metrics-grid" style={{ marginBottom: 16 }}>
              <div className="glass-subtle metric-card" style={{ padding: '14px 16px' }}>
                <div className="metric-head">
                  <span>Registered Guests</span>
                  <Users size={15} color="var(--accent-indigo)" />
                </div>
                <div className="metric-value" style={{ fontSize: '1.45rem' }}>{report.totalGuests}</div>
                <div className="metric-sub">
                  <span>{report.activeRuleCount} active rules ({report.hardRuleCount} hard, {report.softRuleCount} soft)</span>
                </div>
              </div>

              <div className="glass-subtle metric-card" style={{ padding: '14px 16px' }}>
                <div className="metric-head">
                  <span>Available Seats</span>
                  <Table2 size={15} color={report.seatSurplus < 0 ? 'var(--rose)' : 'var(--emerald)'} />
                </div>
                <div className={`metric-value ${report.seatSurplus < 0 ? 'text-rose' : 'text-emerald'}`} style={{ fontSize: '1.45rem' }}>
                  {report.totalSeats}
                </div>
                <div className="metric-sub">
                  <span>
                    {report.seatSurplus >= 0
                      ? `+${report.seatSurplus} spare seat${report.seatSurplus === 1 ? '' : 's'}`
                      : `Short by ${Math.abs(report.seatSurplus)} seat${Math.abs(report.seatSurplus) === 1 ? '' : 's'}`}
                  </span>
                </div>
              </div>

              <div className="glass-subtle metric-card" style={{ padding: '14px 16px' }}>
                <div className="metric-head">
                  <span>Accessibility Compatibility</span>
                  <Accessibility size={15} color={report.wheelchairGuests > report.accessibleSeats ? 'var(--rose)' : 'var(--emerald)'} />
                </div>
                <div
                  className={`metric-value ${report.wheelchairGuests > report.accessibleSeats ? 'text-rose' : 'text-emerald'}`}
                  style={{ fontSize: '1.45rem' }}
                >
                  {report.wheelchairGuests} / {report.accessibleSeats}
                </div>
                <div className="metric-sub">
                  <span>{report.wheelchairGuests} wheelchair guests · {report.accessibleTables} accessible table(s)</span>
                </div>
              </div>

              <div className="glass-subtle metric-card" style={{ padding: '14px 16px' }}>
                <div className="metric-head">
                  <span>Draught-Free Capacity</span>
                  <Wind size={15} color="var(--amber)" />
                </div>
                <div className="metric-value" style={{ fontSize: '1.45rem' }}>
                  {report.seniorGuests} / {report.draughtFreeSeats}
                </div>
                <div className="metric-sub">
                  <span>Warm: {report.warmSeats} · VIP: {report.vipSeats} seats</span>
                </div>
              </div>
            </div>

            {report.canSolve ? (
              <div className="alert-banner alert-emerald" role="status" style={{ marginBottom: 14 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <CheckCircle2 size={18} />
                  <span>
                    <strong>Ready to generate seating.</strong> All structural references and hard-constraint feasibility checks passed.
                  </span>
                </div>
              </div>
            ) : (
              <div className="alert-banner alert-rose" role="alert" style={{ marginBottom: 14 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <ShieldAlert size={18} />
                  <span>
                    <strong>Seating cannot be generated yet.</strong> Fix the blocking issue(s) below — hard constraints will never be silently violated.
                  </span>
                </div>
              </div>
            )}

            {report.errors.length > 0 && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8, marginBottom: 14 }}>
                <h3 className="section-title" style={{ color: 'var(--rose)', fontSize: '0.92rem' }}>
                  Blocking Errors &amp; Infeasibility Explanations ({report.errors.length})
                </h3>
                {report.errors.map((issue, idx) => (
                  <div key={`${issue.code}-${idx}`} className="violation-item violation-hard">
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                      <strong style={{ fontSize: '0.76rem', color: '#9f1239' }}>{issue.code}</strong>
                      <button
                        type="button"
                        className="preset-btn"
                        onClick={() => onJumpToStage(categoryStage(issue.category))}
                      >
                        Fix in {categoryStage(issue.category) === 'tables' ? 'Table Setup' : categoryStage(issue.category) === 'rules' ? 'Seating Rules' : 'Event Setup'}
                      </button>
                    </div>
                    <div style={{ fontSize: '0.86rem' }}>{issue.message}</div>
                    {issue.suggestion && (
                      <div style={{ fontSize: '0.78rem', color: 'var(--ink-secondary)' }}>
                        Suggestion: {issue.suggestion}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            )}

            {report.warnings.length > 0 && (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                <h3 className="section-title" style={{ color: 'var(--amber)', fontSize: '0.92rem', display: 'flex', alignItems: 'center', gap: 6 }}>
                  <AlertTriangle size={15} /> Warnings &amp; Unparsed Notes ({report.warnings.length})
                </h3>
                {report.warnings.map((w, idx) => (
                  <div key={`${w.code}-${idx}`} className="violation-item violation-soft">
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                      <strong style={{ fontSize: '0.76rem', color: '#92400e' }}>{w.code}</strong>
                    </div>
                    <div style={{ fontSize: '0.84rem' }}>{w.message}</div>
                    {w.suggestion && (
                      <div style={{ fontSize: '0.76rem', color: 'var(--ink-secondary)' }}>{w.suggestion}</div>
                    )}
                  </div>
                ))}
              </div>
            )}

            {report.unparsedNotes && report.unparsedNotes.length > 0 && (
              <div className="glass-subtle" style={{ padding: 12, marginTop: 12 }}>
                <strong style={{ fontSize: '0.82rem', display: 'block', marginBottom: 6 }}>
                  Free-text notes NOT automatically enforced ({report.unparsedNotes.length})
                </strong>
                <ul style={{ margin: 0, paddingLeft: 18, fontSize: '0.8rem', color: 'var(--ink-secondary)' }}>
                  {report.unparsedNotes.map((n) => (
                    <li key={n.id}>
                      <strong>{n.guestName}:</strong> “{n.sourceText}” — {n.summary}
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </>
        )}
      </div>

      <div className="stage-footer">
        <button type="button" className="btn btn-glass" onClick={() => onJumpToStage('rules')}>
          <ArrowLeft size={15} />
          <span>Back to Seating Rules</span>
        </button>
        <button
          type="button"
          className="btn btn-primary"
          disabled={!report?.canSolve}
          onClick={onNext}
        >
          <span>Proceed to Generate Seating</span>
          <ArrowRight size={15} />
        </button>
      </div>
    </section>
  );
}
