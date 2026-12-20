import { ArrowRightLeft, CheckCircle2, ChevronRight, ShieldAlert, SlidersHorizontal, Users } from 'lucide-react';
import type { SeatingPlan } from '../types/domain';

export type InspectorMode = 'conflicts' | 'soft' | 'disruption';

interface MetricsStripProps {
  plan: SeatingPlan | null;
  onInspect: (mode: InspectorMode) => void;
}

export function MetricsStrip({ plan, onInspect }: MetricsStripProps) {
  const totalGuests = plan?.guests.length ?? 0;
  const assignedCount = plan ? Object.keys(plan.assignments ?? {}).length : 0;
  const metrics = plan?.metrics;

  const seatsCap =
    metrics?.seatsCapacity ??
    (plan?.tables.reduce((acc, t) => acc + t.capacity, 0) ?? 0);
  const utilPct = seatsCap > 0 ? Math.round((assignedCount / seatsCap) * 100) : 0;

  const hardCount = metrics?.hardViolationCount ?? 0;
  const softCount = metrics?.softRelaxedCount ?? 0;
  const disruption = plan?.disruption;

  return (
    <section className="metrics-grid" aria-label="Solver Metrics">
      {/* 1. Guests Seated */}
      <div className="glass-card metric-card">
        <div className="metric-head">
          <span>Guests Seated</span>
          <span
            className="metric-icon"
            style={{ background: 'var(--accent-indigo-soft)', color: 'var(--accent-indigo)' }}
          >
            <Users size={16} />
          </span>
        </div>
        <div className="metric-value">
          {assignedCount} <span style={{ fontSize: '1rem', fontWeight: 500, color: 'var(--ink-muted)' }}>/ {totalGuests}</span>
        </div>
        <div className="metric-sub">
          <span>{seatsCap} hall seats ({utilPct}% filled)</span>
          {metrics && (
            <span>
              {metrics.familiesTogether}/{metrics.familiesTotal} families intact
            </span>
          )}
        </div>
      </div>

      {/* 2. Hard Conflicts */}
      <button
        type="button"
        className="glass-card metric-card metric-card-clickable"
        onClick={() => onInspect('conflicts')}
      >
        <div className="metric-head">
          <span>Hard Conflicts</span>
          <span
            className="metric-icon"
            style={{
              background: hardCount > 0 ? 'var(--rose-soft)' : 'var(--emerald-soft)',
              color: hardCount > 0 ? 'var(--rose)' : 'var(--emerald)',
            }}
          >
            {hardCount > 0 ? <ShieldAlert size={16} /> : <CheckCircle2 size={16} />}
          </span>
        </div>
        <div className={`metric-value ${hardCount > 0 ? 'text-rose' : 'text-emerald'}`}>
          {metrics ? hardCount : '—'}
        </div>
        <div className="metric-sub">
          <span>
            {!metrics
              ? 'Waiting for initial solve'
              : hardCount === 0
                ? 'All capacity, wheelchair & feud rules met'
                : 'Unresolvable conflict detected'}
          </span>
          <ChevronRight size={14} />
        </div>
      </button>

      {/* 3. Soft Constraints Relaxed */}
      <button
        type="button"
        className="glass-card metric-card metric-card-clickable"
        onClick={() => onInspect('soft')}
      >
        <div className="metric-head">
          <span>Soft Constraints Relaxed</span>
          <span
            className="metric-icon"
            style={{
              background: softCount > 0 ? 'var(--amber-soft)' : 'var(--emerald-soft)',
              color: softCount > 0 ? 'var(--amber)' : 'var(--emerald)',
            }}
          >
            <SlidersHorizontal size={16} />
          </span>
        </div>
        <div className={`metric-value ${softCount > 0 ? 'text-amber' : 'text-emerald'}`}>
          {metrics ? softCount : '—'}
        </div>
        <div className="metric-sub">
          <span>
            {!metrics
              ? 'Penalty breakdown after solve'
              : softCount === 0
                ? 'Every soft preference honored'
                : 'Click to inspect bent rules & reasons'}
          </span>
          <ChevronRight size={14} />
        </div>
      </button>

      {/* 4. Guests Moved on Last Re-solve */}
      <button
        type="button"
        className="glass-card metric-card metric-card-clickable"
        onClick={() => onInspect('disruption')}
      >
        <div className="metric-head">
          <span>Guests Moved (Re-solve)</span>
          <span
            className="metric-icon"
            style={{ background: 'var(--emerald-soft)', color: 'var(--emerald)' }}
          >
            <ArrowRightLeft size={16} />
          </span>
        </div>
        <div className="metric-value text-indigo">
          {disruption
            ? disruption.movedCount === 0
              ? '0 moved'
              : `Only ${disruption.movedCount} moved`
            : '—'}
        </div>
        <div className="metric-sub">
          <span>
            {disruption
              ? `${disruption.churnPercent.toFixed(1)}% churn · +${disruption.newlyAddedCount} new RSVP`
              : 'Add an RSVP to test minimal disruption'}
          </span>
          <ChevronRight size={14} />
        </div>
      </button>
    </section>
  );
}
