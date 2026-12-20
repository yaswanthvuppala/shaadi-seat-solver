import { useMemo, useState } from 'react';
import {
  Accessibility,
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  CheckCircle2,
  Plus,
  Search,
  Sparkles,
  Trash2,
} from 'lucide-react';
import type {
  Constraint,
  ConstraintType,
  NoteInterpretationResult,
  PlanSettings,
  SeatingPlan,
  Severity,
  TableZone,
} from '../types/domain';
import { formatZoneLabel } from '../utils/palette';

interface SeatingRulesManagerProps {
  plan: SeatingPlan;
  busy: boolean;
  onUpdateSettings: (settings: PlanSettings) => Promise<void>;
  onAddConstraint: (constraint: Constraint) => Promise<void>;
  onToggleConstraint: (constraint: Constraint) => Promise<void>;
  onDeleteConstraint: (constraintId: string) => Promise<void>;
  onScanNotes: () => Promise<NoteInterpretationResult>;
  onApplyNotes: (opts: { constraintIds: string[]; applyWheelchair: boolean }) => Promise<void>;
  onAcknowledgeNote: (guestId: string, sourceText: string) => Promise<NoteInterpretationResult | null>;
  onBack: () => void;
  onNext: () => void;
}

export function SeatingRulesManager({
  plan,
  busy,
  onUpdateSettings,
  onAddConstraint,
  onToggleConstraint,
  onDeleteConstraint,
  onScanNotes,
  onApplyNotes,
  onAcknowledgeNote,
  onBack,
  onNext,
}: SeatingRulesManagerProps) {
  const settings: PlanSettings = plan.settings ?? {
    seniorAvoidDraught: true,
    familyGroupingMode: 'soft',
  };

  const [ruleType, setRuleType] = useState<ConstraintType>('keep_together');
  const [severity, setSeverity] = useState<Severity>('hard');
  const [selectedGuestIds, setSelectedGuestIds] = useState<string[]>([]);
  const [targetTableId, setTargetTableId] = useState<string>(plan.tables[0]?.id ?? '');
  const [targetZone, setTargetZone] = useState<TableZone>('warm');
  const [reason, setReason] = useState('');
  const [weight, setWeight] = useState<string>('');
  const [guestSearch, setGuestSearch] = useState('');
  const [localError, setLocalError] = useState<string | null>(null);

  const [noteResult, setNoteResult] = useState<NoteInterpretationResult | null>(null);
  const [selectedNoteIds, setSelectedNoteIds] = useState<string[]>([]);
  const [applyWheelchairNote, setApplyWheelchairNote] = useState(true);

  const guestMap = useMemo(() => new Map(plan.guests.map((g) => [g.id, g])), [plan.guests]);
  const tableMap = useMemo(() => new Map(plan.tables.map((t) => [t.id, t])), [plan.tables]);

  const filteredGuests = useMemo(() => {
    const q = guestSearch.trim().toLowerCase();
    return plan.guests.filter((g) => !q || g.name.toLowerCase().includes(q));
  }, [plan.guests, guestSearch]);

  const handleRuleTypeChange = (next: ConstraintType) => {
    setRuleType(next);
    setSelectedGuestIds([]);
    setLocalError(null);
    if (next === 'must_separate' || next === 'pin_table' || next === 'keep_together') {
      setSeverity('hard');
    } else {
      setSeverity('soft');
    }
  };

  const toggleGuest = (id: string) => {
    setLocalError(null);
    if (ruleType === 'must_separate') {
      if (selectedGuestIds.includes(id)) {
        setSelectedGuestIds(selectedGuestIds.filter((x) => x !== id));
      } else if (selectedGuestIds.length < 2) {
        setSelectedGuestIds([...selectedGuestIds, id]);
      } else {
        setSelectedGuestIds([selectedGuestIds[1], id]);
      }
      return;
    }
    if (selectedGuestIds.includes(id)) {
      setSelectedGuestIds(selectedGuestIds.filter((x) => x !== id));
    } else {
      setSelectedGuestIds([...selectedGuestIds, id]);
    }
  };

  const handleCreateRule = async (e: React.FormEvent) => {
    e.preventDefault();
    setLocalError(null);
    if (ruleType === 'must_separate' && selectedGuestIds.length !== 2) {
      setLocalError('Select exactly 2 guests for "Must sit separately".');
      return;
    }
    if (ruleType === 'keep_together' && selectedGuestIds.length < 2) {
      setLocalError('Select at least 2 guests for "Must sit together".');
      return;
    }
    if ((ruleType === 'prefer_zone' || ruleType === 'avoid_draught' || ruleType === 'pin_table') && selectedGuestIds.length < 1) {
      setLocalError('Select at least 1 guest for this rule.');
      return;
    }
    if (ruleType === 'pin_table' && !targetTableId) {
      setLocalError('Select a table to pin the guest(s) to.');
      return;
    }

    const effectiveSeverity: Severity =
      ruleType === 'avoid_draught' || ruleType === 'prefer_zone' ? 'soft' : severity;

    const payload: Constraint = {
      type: ruleType,
      severity: effectiveSeverity,
      guestIds: selectedGuestIds,
      ...(ruleType === 'pin_table' ? { tableId: targetTableId } : {}),
      ...(ruleType === 'prefer_zone' ? { zone: targetZone } : {}),
      ...(weight && effectiveSeverity === 'soft' && Number(weight) > 0 ? { weight: Number(weight) } : {}),
      reason: reason.trim() || undefined,
      active: true,
    };

    await onAddConstraint(payload);
    setSelectedGuestIds([]);
    setReason('');
    setWeight('');
  };

  const describeConstraint = (c: Constraint) => {
    const names = c.guestIds.map((id) => guestMap.get(id)?.name ?? id);
    switch (c.type) {
      case 'must_separate':
        return `Separate ${names.join(' & ')}`;
      case 'keep_together':
        return `Keep together: ${names.join(', ')}`;
      case 'pin_table':
        return `Pin ${names.join(', ')} → ${tableMap.get(c.tableId ?? '')?.label ?? c.tableId}`;
      case 'avoid_draught':
        return `Avoid draught: ${names.join(', ')}`;
      case 'prefer_zone':
        return `Prefer ${formatZoneLabel(c.zone)}: ${names.join(', ')}`;
      default:
        return `${c.type}: ${names.join(', ')}`;
    }
  };

  const hardRules = (plan.constraints ?? []).filter((c) => c.severity !== 'soft');
  const softRules = (plan.constraints ?? []).filter((c) => c.severity === 'soft');
  const guestsWithNotesCount = plan.guests.filter((g) => Boolean(g.notes?.trim())).length;

  const handleScanNotes = async () => {
    const res = await onScanNotes();
    setNoteResult(res);
    setSelectedNoteIds((res.suggestedConstraints ?? []).map((c) => c.id!).filter(Boolean));
    setApplyWheelchairNote((res.wheelchairGuestIds?.length ?? 0) > 0);
  };

  return (
    <section className="stage-stack">
      {/* Global Policies */}
      <div className="glass-card section-card">
        <div className="section-head">
          <div>
            <h2 className="section-title">Core Seating Policies</h2>
            <p className="section-sub">
              Hard constraints are never violated. Soft preferences guide optimization when feasible.
            </p>
          </div>
        </div>

        <div className="policy-grid">
          <div className="glass-subtle policy-card">
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
              <strong style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: '0.88rem' }}>
                <Accessibility size={16} color="var(--emerald)" /> Wheelchair Accessibility
              </strong>
              <span className="tag tag-hard">Always Hard</span>
            </div>
            <p style={{ margin: 0, fontSize: '0.78rem', color: 'var(--ink-secondary)' }}>
              Wheelchair users are only ever assigned to tables marked <strong>Wheelchair Accessible</strong>.
            </p>
          </div>

          <div className="glass-subtle policy-card">
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
              <strong style={{ fontSize: '0.88rem' }}>Senior Guests &amp; Draughts</strong>
              <span className="tag tag-soft">Soft Preference</span>
            </div>
            <label className="mini-check" style={{ fontSize: '0.8rem' }}>
              <input
                type="checkbox"
                checked={settings.seniorAvoidDraught}
                disabled={busy}
                onChange={(e) =>
                  void onUpdateSettings({ ...settings, seniorAvoidDraught: e.target.checked })
                }
              />
              <span>Prefer senior guests away from doors &amp; draughts</span>
            </label>
          </div>

          <div className="glass-subtle policy-card">
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
              <strong style={{ fontSize: '0.88rem' }}>Family Grouping</strong>
              <span className={`tag ${settings.familyGroupingMode === 'strict' ? 'tag-hard' : 'tag-soft'}`}>
                {settings.familyGroupingMode === 'strict' ? 'Hard Requirement' : 'Soft Preference'}
              </span>
            </div>
            <div className="filter-pills">
              <button
                type="button"
                disabled={busy}
                className={`filter-pill ${settings.familyGroupingMode === 'soft' ? 'filter-pill-active' : ''}`}
                onClick={() => void onUpdateSettings({ ...settings, familyGroupingMode: 'soft' })}
              >
                Preference (Soft)
              </button>
              <button
                type="button"
                disabled={busy}
                className={`filter-pill ${settings.familyGroupingMode === 'strict' ? 'filter-pill-active' : ''}`}
                onClick={() => void onUpdateSettings({ ...settings, familyGroupingMode: 'strict' })}
              >
                Strict (Hard)
              </button>
            </div>
          </div>
        </div>
      </div>

      {/* Rule Builder */}
      <div className="glass-card section-card">
        <div className="section-head">
          <div>
            <h2 className="section-title">Rule Builder</h2>
            <p className="section-sub">
              Choose guests with searchable selectors — no JSON editing required.
            </p>
          </div>
        </div>

        <div className="filter-pills" style={{ marginBottom: 14 }}>
          {[
            { id: 'keep_together', label: 'Must sit together' },
            { id: 'must_separate', label: 'Must sit separately' },
            { id: 'prefer_zone', label: 'Zone preference' },
            { id: 'avoid_draught', label: 'Avoid draught' },
            { id: 'pin_table', label: 'Custom: Pin to table' },
          ].map((opt) => (
            <button
              key={opt.id}
              type="button"
              className={`filter-pill ${ruleType === opt.id ? 'filter-pill-active' : ''}`}
              onClick={() => handleRuleTypeChange(opt.id as ConstraintType)}
            >
              {opt.label}
            </button>
          ))}
        </div>

        <form className="form-stack" onSubmit={handleCreateRule}>
          <div className="form-grid-2">
            <div className="glass-subtle selector-box">
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <span className="form-label" style={{ marginBottom: 0 }}>
                  Select guests ({selectedGuestIds.length}
                  {ruleType === 'must_separate' ? '/2 required' : ' selected'})
                </span>
              </div>
              <div className="search-box search-box-compact">
                <Search size={13} color="var(--ink-muted)" />
                <input
                  type="text"
                  placeholder="Search registered guests…"
                  value={guestSearch}
                  onChange={(e) => setGuestSearch(e.target.value)}
                />
              </div>
              <div className="selector-list">
                {plan.guests.length === 0 ? (
                  <div style={{ fontSize: '0.78rem', color: 'var(--ink-muted)', padding: '6px 2px' }}>
                    Add guests in Stage 1 first.
                  </div>
                ) : (
                  filteredGuests.map((g) => (
                    <label key={g.id} className="selector-row">
                      <input
                        type="checkbox"
                        checked={selectedGuestIds.includes(g.id)}
                        onChange={() => toggleGuest(g.id)}
                      />
                      <span>{g.name}</span>
                    </label>
                  ))
                )}
              </div>
            </div>

            <div className="form-stack">
              {(ruleType === 'keep_together' || ruleType === 'must_separate' || ruleType === 'pin_table') && (
                <div>
                  <span className="form-label">Constraint strength</span>
                  <div className="filter-pills">
                    <button
                      type="button"
                      className={`filter-pill ${severity === 'hard' ? 'filter-pill-active' : ''}`}
                      onClick={() => setSeverity('hard')}
                    >
                      Hard (Never violate)
                    </button>
                    <button
                      type="button"
                      className={`filter-pill ${severity === 'soft' ? 'filter-pill-active' : ''}`}
                      onClick={() => setSeverity('soft')}
                    >
                      Soft (Preference)
                    </button>
                  </div>
                </div>
              )}

              {ruleType === 'prefer_zone' && (
                <div>
                  <label className="form-label" htmlFor="rule-zone-select">
                    Preferred zone
                  </label>
                  <select
                    id="rule-zone-select"
                    className="text-input"
                    value={targetZone}
                    onChange={(e) => setTargetZone(e.target.value as TableZone)}
                  >
                    <option value="warm">Warm</option>
                    <option value="vip">VIP</option>
                    <option value="neutral">Neutral</option>
                  </select>
                </div>
              )}

              {ruleType === 'pin_table' && (
                <div>
                  <label className="form-label" htmlFor="rule-table-select">
                    Target table
                  </label>
                  <select
                    id="rule-table-select"
                    className="text-input"
                    value={targetTableId}
                    onChange={(e) => setTargetTableId(e.target.value)}
                  >
                    <option value="">Choose table…</option>
                    {plan.tables.map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.label} ({t.capacity} seats · {formatZoneLabel(t.zone)})
                      </option>
                    ))}
                  </select>
                </div>
              )}

              <div>
                <label className="form-label" htmlFor="rule-reason-input">
                  Reason / explanation (optional)
                </label>
                <input
                  id="rule-reason-input"
                  type="text"
                  className="text-input"
                  placeholder="e.g., Caregiver must sit next to Ramesh"
                  value={reason}
                  onChange={(e) => setReason(e.target.value)}
                />
              </div>

              {(severity === 'soft' || ruleType === 'prefer_zone' || ruleType === 'avoid_draught') && (
                <div>
                  <label className="form-label" htmlFor="rule-weight-input">
                    Custom priority weight (optional)
                  </label>
                  <input
                    id="rule-weight-input"
                    type="number"
                    min={1}
                    max={5000}
                    className="text-input"
                    placeholder="Default penalty weight"
                    value={weight}
                    onChange={(e) => setWeight(e.target.value)}
                  />
                </div>
              )}

              {localError && (
                <div className="alert-banner alert-rose" role="alert" style={{ padding: '8px 12px' }}>
                  <span>{localError}</span>
                </div>
              )}

              <button type="submit" className="btn btn-primary" disabled={busy || plan.guests.length === 0} style={{ alignSelf: 'flex-start' }}>
                <Plus size={15} />
                <span>Add Seating Rule</span>
              </button>
            </div>
          </div>
        </form>
      </div>

      {/* Free-Text Notes Interpreter */}
      <div className="glass-card section-card">
        <div className="section-head">
          <div>
            <h2 className="section-title">Free-Text Guest Notes Review ({guestsWithNotesCount})</h2>
            <p className="section-sub">
              Convert supported notes into structured rules for your confirmation. Unsupported instructions are flagged honestly and never silently dropped.
            </p>
          </div>
          <button
            type="button"
            className="btn btn-glass"
            disabled={busy || guestsWithNotesCount === 0}
            onClick={() => void handleScanNotes()}
          >
            <Sparkles size={15} />
            <span>Analyze Guest Notes</span>
          </button>
        </div>

        {noteResult && (
          <div className="form-stack">
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
              <span className={`tag ${noteResult.provider === 'bedrock' ? 'tag-vip' : 'tag-standard'}`}>
                Interpreter: {noteResult.provider === 'bedrock' ? 'Amazon Bedrock (Converse)' : 'Deterministic Local Parser'}
              </span>
              {noteResult.fallbackReason && (
                <span className="tag tag-warm">{noteResult.fallbackReason}</span>
              )}
            </div>

            {noteResult.entries.length === 0 ? (
              <div className="glass-subtle empty-inline">No free-text instructions found on registered guests.</div>
            ) : (
              <>
                <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                  {noteResult.entries.map((entry) => {
                    const isUnsupported = entry.status === 'unsupported';
                    const isDone = entry.status === 'already_applied' || entry.status === 'acknowledged';
                    const isConstraint = Boolean(entry.constraintId);
                    return (
                      <div
                        key={entry.id}
                        className={`violation-item ${isUnsupported ? 'violation-soft' : ''}`}
                        style={
                          entry.status === 'suggested'
                            ? { borderColor: 'rgba(16, 185, 129, 0.35)', background: 'rgba(236, 253, 245, 0.65)' }
                            : isDone
                              ? { borderColor: 'rgba(148, 163, 184, 0.3)', background: 'rgba(248, 250, 252, 0.7)' }
                              : undefined
                        }
                      >
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                          <strong style={{ fontSize: '0.82rem' }}>
                            {entry.guestName}: “{entry.sourceText}”
                          </strong>
                          <span
                            className={`tag ${
                              isUnsupported
                                ? 'tag-warm'
                                : entry.status === 'acknowledged' || entry.status === 'already_applied'
                                  ? 'tag-standard'
                                  : 'tag-accessible'
                            }`}
                          >
                            {isUnsupported ? (
                              <>
                                <AlertTriangle size={11} /> Unsupported — NOT applied
                              </>
                            ) : entry.status === 'already_applied' ? (
                              <>
                                <CheckCircle2 size={11} /> Already enforced
                              </>
                            ) : entry.status === 'acknowledged' ? (
                              <>Informational only (not enforced)</>
                            ) : (
                              <>
                                <CheckCircle2 size={11} /> Ready to confirm
                              </>
                            )}
                          </span>
                        </div>
                        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8, fontSize: '0.78rem' }}>
                          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                            {entry.status === 'suggested' && isConstraint && (
                              <input
                                type="checkbox"
                                checked={selectedNoteIds.includes(entry.constraintId!)}
                                onChange={() =>
                                  setSelectedNoteIds((prev) =>
                                    prev.includes(entry.constraintId!)
                                      ? prev.filter((x) => x !== entry.constraintId)
                                      : [...prev, entry.constraintId!],
                                  )
                                }
                              />
                            )}
                            <span>{entry.summary}</span>
                          </div>
                          {isUnsupported && entry.guestId && (
                            <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                              <button
                                type="button"
                                className="preset-btn"
                                onClick={() => {
                                  setRuleType('keep_together');
                                  setSelectedGuestIds([entry.guestId!]);
                                  setReason(entry.sourceText);
                                  document.getElementById('rule-reason-input')?.focus();
                                }}
                              >
                                Convert to Rule
                              </button>
                              <button
                                type="button"
                                className="preset-btn"
                                disabled={busy}
                                onClick={async () => {
                                  const refreshed = await onAcknowledgeNote(entry.guestId!, entry.sourceText);
                                  if (refreshed) setNoteResult(refreshed);
                                }}
                              >
                                Mark Informational Only
                              </button>
                            </div>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>

                {(noteResult.suggestedConstraints.length > 0 || (noteResult.wheelchairGuestIds?.length ?? 0) > 0) && (
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
                    {(noteResult.wheelchairGuestIds?.length ?? 0) > 0 && (
                      <label className="mini-check" style={{ fontSize: '0.8rem' }}>
                        <input
                          type="checkbox"
                          checked={applyWheelchairNote}
                          onChange={(e) => setApplyWheelchairNote(e.target.checked)}
                        />
                        <span>Also apply wheelchair access flags detected in notes</span>
                      </label>
                    )}
                    <button
                      type="button"
                      className="btn btn-primary"
                      disabled={busy || (selectedNoteIds.length === 0 && !applyWheelchairNote)}
                      onClick={async () => {
                        await onApplyNotes({
                          constraintIds: selectedNoteIds,
                          applyWheelchair: applyWheelchairNote && (noteResult.wheelchairGuestIds?.length ?? 0) > 0,
                        });
                        setNoteResult(null);
                      }}
                    >
                      <span>Confirm &amp; Apply Selected Rules</span>
                    </button>
                  </div>
                )}
              </>
            )}
          </div>
        )}
      </div>

      {/* Active Rules Split */}
      <div className="form-grid-2">
        <div className="glass-card section-card">
          <h3 className="section-title" style={{ marginBottom: 10 }}>
            Hard Constraints ({hardRules.length})
          </h3>
          {hardRules.length === 0 ? (
            <div className="glass-subtle empty-inline">No explicit hard rules added yet.</div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              {hardRules.map((c) => (
                <div key={c.id} className="glass-subtle rule-row">
                  <div>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      <span className="tag tag-hard">HARD</span>
                      <strong style={{ fontSize: '0.84rem' }}>{describeConstraint(c)}</strong>
                      {c.active === false && <span className="tag tag-standard">Paused</span>}
                    </div>
                    {c.reason && <div style={{ fontSize: '0.75rem', color: 'var(--ink-secondary)', marginTop: 3 }}>{c.reason}</div>}
                  </div>
                  <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                    <button type="button" className="preset-btn" disabled={busy} onClick={() => void onToggleConstraint(c)}>
                      {c.active === false ? 'Enable' : 'Pause'}
                    </button>
                    <button
                      type="button"
                      className="icon-btn"
                      style={{ width: 28, height: 28 }}
                      aria-label={`Delete rule ${c.id}`}
                      disabled={busy || !c.id}
                      onClick={() => c.id && void onDeleteConstraint(c.id)}
                    >
                      <Trash2 size={13} />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="glass-card section-card">
          <h3 className="section-title" style={{ marginBottom: 10 }}>
            Soft Preferences ({softRules.length})
          </h3>
          {softRules.length === 0 ? (
            <div className="glass-subtle empty-inline">No explicit soft preference rules added yet.</div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              {softRules.map((c) => (
                <div key={c.id} className="glass-subtle rule-row">
                  <div>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                      <span className="tag tag-soft">SOFT</span>
                      <strong style={{ fontSize: '0.84rem' }}>{describeConstraint(c)}</strong>
                      {c.active === false && <span className="tag tag-standard">Paused</span>}
                    </div>
                    {c.reason && <div style={{ fontSize: '0.75rem', color: 'var(--ink-secondary)', marginTop: 3 }}>{c.reason}</div>}
                  </div>
                  <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                    <button type="button" className="preset-btn" disabled={busy} onClick={() => void onToggleConstraint(c)}>
                      {c.active === false ? 'Enable' : 'Pause'}
                    </button>
                    <button
                      type="button"
                      className="icon-btn"
                      style={{ width: 28, height: 28 }}
                      aria-label={`Delete rule ${c.id}`}
                      disabled={busy || !c.id}
                      onClick={() => c.id && void onDeleteConstraint(c.id)}
                    >
                      <Trash2 size={13} />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      <div className="stage-footer">
        <button type="button" className="btn btn-glass" onClick={onBack}>
          <ArrowLeft size={15} />
          <span>Back to Table Setup</span>
        </button>
        <button type="button" className="btn btn-primary" onClick={onNext}>
          <span>Continue to Validation</span>
          <ArrowRight size={15} />
        </button>
      </div>
    </section>
  );
}
