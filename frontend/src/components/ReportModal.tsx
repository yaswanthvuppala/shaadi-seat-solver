import { useEffect, useState } from "react";
import { X } from "lucide-react";
import { HAZARD_CATEGORY_LABELS, MAX_REPORT_DESCRIPTION_LENGTH } from "@/lib/constants";
import type { Coordinate, HazardCategory, ReportInput } from "@/types/api";

interface ReportModalProps {
  isOpen: boolean;
  coordinate: Coordinate | null;
  submitting: boolean;
  serverError: string | null;
  onClose: () => void;
  onSubmit: (payload: ReportInput) => Promise<void> | void;
}

const CATEGORIES = Object.keys(HAZARD_CATEGORY_LABELS) as HazardCategory[];

export function ReportModal({
  isOpen,
  coordinate,
  submitting,
  serverError,
  onClose,
  onSubmit,
}: ReportModalProps) {
  const [category, setCategory] = useState<HazardCategory | "">("");
  const [severity, setSeverity] = useState<number>(3);
  const [description, setDescription] = useState<string>("");
  const [validationError, setValidationError] = useState<string | null>(null);

  useEffect(() => {
    if (isOpen) {
      setValidationError(null);
    }
  }, [isOpen, coordinate]);

  if (!isOpen) return null;

  const trimmedLength = description.trim().length;

  const handleSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setValidationError(null);

    if (
      !coordinate ||
      !Number.isFinite(coordinate.lat) ||
      !Number.isFinite(coordinate.lng)
    ) {
      setValidationError("Please click a valid location on the map first.");
      return;
    }

    if (!category) {
      setValidationError("Please select a hazard category.");
      return;
    }

    if (!Number.isInteger(severity) || severity < 1 || severity > 5) {
      setValidationError("Severity must be between 1 and 5.");
      return;
    }

    const trimmed = description.trim();
    if (trimmed.length === 0) {
      setValidationError("Please enter a short hazard description.");
      return;
    }

    if (trimmed.length > MAX_REPORT_DESCRIPTION_LENGTH) {
      setValidationError(
        `Description must be at most ${MAX_REPORT_DESCRIPTION_LENGTH} characters.`
      );
      return;
    }

    await onSubmit({
      category,
      severity,
      lat: coordinate.lat,
      lng: coordinate.lng,
      description: trimmed,
    });
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/75 p-4 backdrop-blur-sm"
      role="dialog"
      aria-modal="true"
      aria-labelledby="report-modal-title"
    >
      <div className="w-full max-w-md rounded-2xl border border-slate-700 bg-slate-900 p-5 shadow-2xl">
        <div className="flex items-start justify-between gap-3">
          <div>
            <h2 id="report-modal-title" className="text-base font-semibold text-white">
              Report Pedestrian Hazard
            </h2>
            <p className="mt-0.5 text-xs text-slate-400">
              Unverified community observation · Expires automatically after 7 days
            </p>
          </div>
          <button
            type="button"
            aria-label="Close report modal"
            onClick={onClose}
            className="rounded-lg p-1 text-slate-400 transition hover:bg-slate-800 hover:text-white"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>

        <form onSubmit={handleSubmit} noValidate className="mt-4 space-y-3.5">
          <div className="rounded-lg border border-slate-800 bg-slate-950/70 px-3 py-2 text-xs">
            <span className="font-medium text-slate-400">Selected Coordinates: </span>
            <span className="font-mono text-slate-200">
              {coordinate
                ? `${coordinate.lat.toFixed(6)}, ${coordinate.lng.toFixed(6)}`
                : "No map location selected"}
            </span>
          </div>

          <label className="block text-xs font-medium text-slate-200">
            Hazard Category <span className="text-rose-400">*</span>
            <select
              aria-label="Hazard Category"
              value={category}
              onChange={(e) => setCategory(e.target.value as HazardCategory | "")}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white focus:border-teal-400 focus:outline-none"
            >
              <option value="">Select category…</option>
              {CATEGORIES.map((cat) => (
                <option key={cat} value={cat}>
                  {HAZARD_CATEGORY_LABELS[cat]}
                </option>
              ))}
            </select>
          </label>

          <div>
            <label htmlFor="report-severity" className="block text-xs font-medium text-slate-200">
              Severity (1 = Minor, 5 = Critical) <span className="text-rose-400">*</span>
            </label>
            <select
              id="report-severity"
              aria-label="Severity"
              value={severity}
              onChange={(e) => setSeverity(Number(e.target.value))}
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white focus:border-teal-400 focus:outline-none"
            >
              <option value={1}>1 — Minor inconvenience</option>
              <option value={2}>2 — Low hazard</option>
              <option value={3}>3 — Moderate hazard</option>
              <option value={4}>4 — High hazard</option>
              <option value={5}>5 — Severe hazard / impassable</option>
            </select>
          </div>

          <div>
            <div className="flex items-center justify-between text-xs">
              <label htmlFor="report-description" className="font-medium text-slate-200">
                Description <span className="text-rose-400">*</span>
              </label>
              <span
                className={
                  trimmedLength > MAX_REPORT_DESCRIPTION_LENGTH
                    ? "text-rose-400"
                    : "text-slate-400"
                }
              >
                {trimmedLength}/{MAX_REPORT_DESCRIPTION_LENGTH}
              </span>
            </div>
            <textarea
              id="report-description"
              aria-label="Description"
              rows={3}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Describe what pedestrians should know (e.g., flooded footpath, dark stretch)…"
              className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder:text-slate-500 focus:border-teal-400 focus:outline-none"
            />
          </div>

          {(validationError || serverError) && (
            <div
              role="alert"
              className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-200"
            >
              {validationError ?? serverError}
            </div>
          )}

          <div className="flex items-center justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-slate-700 bg-slate-800 px-3.5 py-2 text-xs font-medium text-slate-200 hover:bg-slate-700"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="rounded-lg bg-teal-600 px-4 py-2 text-xs font-semibold text-white transition hover:bg-teal-500 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {submitting ? "Submitting…" : "Submit Report"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
