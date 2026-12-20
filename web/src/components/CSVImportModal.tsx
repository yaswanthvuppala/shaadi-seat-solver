import { useMemo, useState } from 'react';
import { AlertTriangle, CheckCircle2, FileUp, Trash2, Upload, X } from 'lucide-react';
import type { Guest } from '../types/domain';
import {
  CSV_TEMPLATE,
  formatUnresolvedNote,
  makeCSVTempId,
  parseGuestsCSV,
  resolveCSVReferences,
  type ParsedCSVGuestRow,
  type ReferenceResolution,
  type ResolvedCSVImportItem,
} from '../utils/csv';

interface CSVImportModalProps {
  existingGuests: Guest[];
  submitting: boolean;
  onClose: () => void;
  onConfirm: (items: ResolvedCSVImportItem[]) => void;
}

const KEEP_IN_NOTES = '__keep_note__';
const SKIP_REF = '__skip__';

function refKey(rowIndex: number, kind: 'with' | 'separate', idx: number): string {
  return `${rowIndex}:${kind}:${idx}`;
}

export function CSVImportModal({
  existingGuests,
  submitting,
  onClose,
  onConfirm,
}: CSVImportModalProps) {
  const [csvText, setCsvText] = useState('');
  const [previewRows, setPreviewRows] = useState<ParsedCSVGuestRow[] | null>(null);
  const [parseError, setParseError] = useState<string | null>(null);
  // Maps "rowIndex:kind:idx" -> guestId / tempId / KEEP_IN_NOTES / SKIP_REF
  const [overrides, setOverrides] = useState<Record<string, string>>({});

  const runParse = (text: string) => {
    setParseError(null);
    setOverrides({});
    const { rows, headerError } = parseGuestsCSV(text);
    if (headerError) {
      setParseError(headerError);
      setPreviewRows(null);
      return;
    }
    if (rows.length === 0) {
      setParseError('No guest rows found below the header.');
      setPreviewRows(null);
      return;
    }
    setPreviewRows(rows);
  };

  const handleFileChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      const content = String(reader.result ?? '');
      setCsvText(content);
      runParse(content);
    };
    reader.readAsText(file);
  };

  const diagnostics = useMemo(
    () => (previewRows ? resolveCSVReferences(previewRows, existingGuests) : []),
    [previewRows, existingGuests],
  );

  const diagByRow = useMemo(
    () => new Map(diagnostics.map((d) => [d.rowIndex, d])),
    [diagnostics],
  );

  const allTargets = useMemo(() => {
    const csvTargets = (previewRows ?? [])
      .filter((r) => !r.error && r.name.trim())
      .map((r) => ({ id: makeCSVTempId(r.rowIndex), name: `${r.name.trim()} (CSV row ${r.rowIndex})` }));
    const existingTargets = existingGuests.map((g) => ({
      id: g.id,
      name: `${g.name} (registered)`,
    }));
    return [...csvTargets, ...existingTargets];
  }, [previewRows, existingGuests]);

  const refStats = useMemo(() => {
    let resolved = 0;
    let unresolved = 0;
    let ambiguous = 0;
    let duplicates = 0;
    for (const d of diagnostics) {
      if (d.isDuplicateExisting) duplicates++;
      for (const r of [...d.mustSitWith, ...d.mustSeparateFrom]) {
        if (r.status === 'resolved') resolved++;
        else if (r.status === 'ambiguous') ambiguous++;
        else if (r.status === 'unresolved') unresolved++;
      }
    }
    return { resolved, unresolved, ambiguous, duplicates };
  }, [diagnostics]);

  const validRows = (previewRows ?? []).filter((r) => !r.error);

  const handleSave = () => {
    const items: ResolvedCSVImportItem[] = validRows.map((row) => {
      const diag = diagByRow.get(row.rowIndex);
      const mustSitWithIds: string[] = [];
      const mustSeparateFromIds: string[] = [];
      const noteParts: string[] = row.notes ? [row.notes] : [];

      const consumeList = (
        list: ReferenceResolution[],
        kind: 'with' | 'separate',
        targetArr: string[],
      ) => {
        list.forEach((ref, idx) => {
          const k = refKey(row.rowIndex, kind, idx);
          const chosen = overrides[k];
          if (ref.status === 'self') return;
          if (ref.status === 'resolved' && ref.matchedGuestId && !chosen) {
            targetArr.push(ref.matchedGuestId);
            return;
          }
          if (chosen === SKIP_REF) return;
          if (chosen && chosen !== KEEP_IN_NOTES) {
            targetArr.push(chosen);
            return;
          }
          // Default for unresolved/ambiguous references: preserve explicitly in notes!
          noteParts.push(formatUnresolvedNote(kind, ref.rawName));
        });
      };

      consumeList(diag?.mustSitWith ?? [], 'with', mustSitWithIds);
      consumeList(diag?.mustSeparateFrom ?? [], 'separate', mustSeparateFromIds);

      return {
        ...row,
        tempId: makeCSVTempId(row.rowIndex),
        mustSitWithIds: Array.from(new Set(mustSitWithIds)),
        mustSeparateFromIds: Array.from(new Set(mustSeparateFromIds)),
        finalNotes: noteParts.join('; '),
      };
    });
    onConfirm(items);
  };

  const renderRefControl = (
    row: ParsedCSVGuestRow,
    kind: 'with' | 'separate',
    ref: ReferenceResolution,
    idx: number,
  ) => {
    const k = refKey(row.rowIndex, kind, idx);
    const selfId = makeCSVTempId(row.rowIndex);
    const labelPrefix = kind === 'with' ? 'With' : 'Apart';

    if (ref.status === 'resolved') {
      return (
        <div key={k} style={{ color: '#065f46', display: 'flex', alignItems: 'center', gap: 4 }}>
          <CheckCircle2 size={11} />
          <span>{labelPrefix}: {ref.matchedLabel}</span>
        </div>
      );
    }
    if (ref.status === 'self') {
      return (
        <div key={k} style={{ color: 'var(--ink-muted)' }}>
          {labelPrefix}: {ref.rawName} (self ignored)
        </div>
      );
    }

    const chosen = overrides[k] ?? KEEP_IN_NOTES;
    const suggestionIds = new Set(ref.candidates.map((c) => c.id));
    const otherTargets = allTargets.filter((t) => t.id !== selfId && !suggestionIds.has(t.id));

    return (
      <div key={k} style={{ display: 'flex', flexDirection: 'column', gap: 3, marginTop: 3 }}>
        <span style={{ color: '#92400e', display: 'flex', alignItems: 'center', gap: 4, fontWeight: 600 }}>
          <AlertTriangle size={11} />
          {labelPrefix} “{ref.rawName}” ({ref.status})
        </span>
        <select
          aria-label={`Resolve ${labelPrefix} reference ${ref.rawName} for ${row.name}`}
          className="text-input input-compact"
          value={chosen}
          onChange={(e) => setOverrides((prev) => ({ ...prev, [k]: e.target.value }))}
        >
          <option value={KEEP_IN_NOTES}>Keep in notes for manual review</option>
          <option value={SKIP_REF}>Skip this reference</option>
          {ref.candidates.length > 0 && (
            <optgroup label="Closest matches">
              {ref.candidates.map((c) => (
                <option key={c.id} value={c.id}>
                  Map → {c.name} ({c.source})
                </option>
              ))}
            </optgroup>
          )}
          {otherTargets.length > 0 && (
            <optgroup label="All guests">
              {otherTargets.map((t) => (
                <option key={t.id} value={t.id}>
                  Map → {t.name}
                </option>
              ))}
            </optgroup>
          )}
        </select>
      </div>
    );
  };

  return (
    <div className="backdrop-blur-overlay modal-center" role="dialog" aria-modal="true" aria-label="Import Guests from CSV">
      <div className="glass-modal modal-wide">
        <div className="modal-header">
          <div>
            <h2 style={{ margin: 0, fontSize: '1.15rem', fontWeight: 700 }}>
              Import Guests from CSV
            </h2>
            <p style={{ margin: '4px 0 0', fontSize: '0.8rem', color: 'var(--ink-secondary)' }}>
              Upload or paste CSV guest data, resolve any ambiguous/unmatched relationships, then confirm to save.
            </p>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close CSV import">
            <X size={16} />
          </button>
        </div>

        <div className="form-stack">
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px', alignItems: 'center' }}>
            <label className="btn btn-glass" style={{ cursor: 'pointer' }}>
              <Upload size={15} />
              <span>Choose CSV file</span>
              <input type="file" accept=".csv,text/csv" onChange={handleFileChange} style={{ display: 'none' }} />
            </label>
            <button
              type="button"
              className="btn btn-glass"
              onClick={() => {
                setCsvText(CSV_TEMPLATE);
                runParse(CSV_TEMPLATE);
              }}
            >
              Show format example
            </button>
          </div>

          <div>
            <label className="form-label" htmlFor="csv-paste-area">
              Or paste CSV text
            </label>
            <textarea
              id="csv-paste-area"
              rows={5}
              className="text-input"
              style={{ fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace', fontSize: '0.78rem' }}
              placeholder="name,family,ageCategory,wheelchair,specialAssistance,avoidDraught,preferredZone,mustSitWith,mustSeparateFrom,notes"
              value={csvText}
              onChange={(e) => setCsvText(e.target.value)}
            />
          </div>

          <div style={{ display: 'flex', justifyContent: 'flex-start' }}>
            <button type="button" className="btn btn-glass" onClick={() => runParse(csvText)}>
              <FileUp size={15} />
              <span>Preview parsed rows</span>
            </button>
          </div>

          {parseError && (
            <div className="alert-banner alert-rose" role="alert">
              <span>{parseError}</span>
            </div>
          )}

          {previewRows && (
            <div className="glass-subtle" style={{ padding: '12px' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 6, marginBottom: '8px' }}>
                <strong style={{ fontSize: '0.84rem' }}>
                  Review before saving: {validRows.length} valid / {previewRows.length} total row(s)
                </strong>
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 5 }}>
                  <span className="tag tag-accessible">{refStats.resolved} resolved</span>
                  {refStats.unresolved > 0 && (
                    <span className="tag tag-warm">{refStats.unresolved} unresolved</span>
                  )}
                  {refStats.ambiguous > 0 && (
                    <span className="tag tag-warm">{refStats.ambiguous} ambiguous</span>
                  )}
                  {refStats.duplicates > 0 && (
                    <span className="tag tag-draught">{refStats.duplicates} duplicate</span>
                  )}
                </div>
              </div>

              <div className="csv-table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Name</th>
                      <th>Family</th>
                      <th>Age</th>
                      <th>Access</th>
                      <th>Zone</th>
                      <th>Relationships &amp; Notes</th>
                      <th />
                    </tr>
                  </thead>
                  <tbody>
                    {previewRows.map((row, idx) => {
                      const diag = diagByRow.get(row.rowIndex);
                      return (
                        <tr key={row.rowIndex} className={row.error ? 'row-error' : ''}>
                          <td>
                            {row.error ? (
                              <span className="text-rose">{row.error}</span>
                            ) : (
                              <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
                                <strong>{row.name}</strong>
                                {diag?.isDuplicateExisting && (
                                  <span className="tag tag-warm">Already in event</span>
                                )}
                              </div>
                            )}
                          </td>
                          <td>{row.familyName || '—'}</td>
                          <td>{row.ageCategory}</td>
                          <td>{row.wheelchairRequired ? 'Wheelchair' : row.specialAssistance || '—'}</td>
                          <td>{row.preferredZone || '—'}</td>
                          <td style={{ fontSize: '0.72rem', minWidth: 210 }}>
                            {(diag?.mustSitWith ?? []).map((ref, rIdx) =>
                              renderRefControl(row, 'with', ref, rIdx),
                            )}
                            {(diag?.mustSeparateFrom ?? []).map((ref, rIdx) =>
                              renderRefControl(row, 'separate', ref, rIdx),
                            )}
                            {row.notes && <div style={{ marginTop: 3 }}>Note: {row.notes}</div>}
                          </td>
                          <td>
                            <button
                              type="button"
                              className="icon-btn"
                              style={{ width: 26, height: 26 }}
                              aria-label="Remove imported row"
                              onClick={() => setPreviewRows((prev) => (prev ?? []).filter((_, i) => i !== idx))}
                            >
                              <Trash2 size={12} />
                            </button>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            </div>
          )}

          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '10px' }}>
            <button type="button" className="btn btn-glass" onClick={onClose} disabled={submitting}>
              Cancel
            </button>
            <button
              type="button"
              className="btn btn-primary"
              disabled={submitting || validRows.length === 0}
              onClick={handleSave}
            >
              <span>{submitting ? 'Saving…' : `Save ${validRows.length} Guest${validRows.length === 1 ? '' : 's'}`}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
