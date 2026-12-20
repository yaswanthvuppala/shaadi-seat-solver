import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  Edit3,
  FlaskConical,
  FolderPlus,
  RefreshCw,
  UserPlus,
  X,
} from 'lucide-react';
import {
  addConstraint,
  addGroup,
  addGuest,
  addGuestsBulk,
  addTable,
  ApiClientError,
  createPlan,
  deleteConstraint,
  deleteGroup,
  deleteGuest,
  deletePlan,
  deleteTable,
  getPlan,
  interpretNotes,
  listPlans,
  pollJobUntilDone,
  seedPlan,
  solvePlan,
  submitRSVP,
  updateConstraint,
  updateGroup,
  updateGuest,
  updatePlan,
  updateTable,
  validatePlan,
} from './api/client';
import { AddRSVPModal } from './components/AddRSVPModal';
import { DemoDataModal } from './components/DemoDataModal';
import { GenerateStage } from './components/GenerateStage';
import { GuestManager } from './components/GuestManager';
import { InspectorDrawer, type DrawerTab } from './components/InspectorDrawer';
import { MetricsStrip, type InspectorMode } from './components/MetricsStrip';
import { SeatingRulesManager } from './components/SeatingRulesManager';
import { StageStepper, type WorkflowStage } from './components/StageStepper';
import { TableGrid } from './components/TableGrid';
import { TableManager } from './components/TableManager';
import { TopControlBar } from './components/TopControlBar';
import { ValidationStage } from './components/ValidationStage';
import type {
  Constraint,
  Group,
  Guest,
  PlanSettings,
  PlanSummary,
  SeatingPlan,
  SolveJob,
  SolveMode,
  Table,
  ValidationReport,
} from './types/domain';
import type { ResolvedCSVImportItem } from './utils/csv';

function computeBudgetMs(guestCount: number): number {
  if (guestCount <= 80) return 600;
  if (guestCount <= 500) return 1400;
  return 2400;
}

export function App() {
  const [plans, setPlans] = useState<PlanSummary[]>([]);
  const [activePlan, setActivePlan] = useState<SeatingPlan | null>(null);
  const [activeJob, setActiveJob] = useState<SolveJob | null>(null);
  const [validation, setValidation] = useState<ValidationReport | null>(null);
  const [validating, setValidating] = useState(false);
  const [stage, setStage] = useState<WorkflowStage>('event');
  const [lastDurationMs, setLastDurationMs] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const [newEventName, setNewEventName] = useState('');
  const [newEventModalOpen, setNewEventModalOpen] = useState(false);
  const [demoModalOpen, setDemoModalOpen] = useState(false);

  const [rsvpOpen, setRsvpOpen] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerTab, setDrawerTab] = useState<DrawerTab>('table');
  const [selectedTableId, setSelectedTableId] = useState<string | null>(null);

  const [movedGuestIds, setMovedGuestIds] = useState<Set<string>>(new Set());
  const [newGuestIds, setNewGuestIds] = useState<Set<string>>(new Set());
  const [pulseHighlights, setPulseHighlights] = useState(false);

  const pollAbortRef = useRef<AbortController | null>(null);
  const pulseTimerRef = useRef<number | null>(null);

  const triggerPulseWindow = useCallback(() => {
    if (pulseTimerRef.current !== null) {
      window.clearTimeout(pulseTimerRef.current);
    }
    setPulseHighlights(true);
    pulseTimerRef.current = window.setTimeout(() => {
      setPulseHighlights(false);
    }, 6000);
  }, []);

  const refreshPlansList = useCallback(async () => {
    const list = await listPlans();
    setPlans(list);
    return list;
  }, []);

  const runValidation = useCallback(async (planId: string) => {
    setValidating(true);
    try {
      const report = await validatePlan(planId);
      setValidation(report);
      return report;
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Validation failed');
      return null;
    } finally {
      setValidating(false);
    }
  }, []);

  const syncPlan = useCallback(
    async (plan: SeatingPlan) => {
      setActivePlan(plan);
      await Promise.all([refreshPlansList(), runValidation(plan.id)]);
    },
    [refreshPlansList, runValidation],
  );

  // Initial load: ONLY fetch existing plans. NEVER auto-seed fake/demo data!
  useEffect(() => {
    let alive = true;
    setBusy(true);
    listPlans()
      .then(async (existing) => {
        if (!alive) return;
        setPlans(existing);
        if (existing.length > 0) {
          const full = await getPlan(existing[0].id);
          if (!alive) return;
          setActivePlan(full);
          setLastDurationMs(full.metrics?.executionTimeMs ?? null);
          const hasAssignments = Object.keys(full.assignments ?? {}).length > 0;
          setStage(hasAssignments ? 'results' : 'event');
          const report = await validatePlan(full.id);
          if (alive) setValidation(report);
        }
      })
      .catch((err: unknown) => {
        if (!alive) return;
        setErrorMsg(err instanceof Error ? err.message : 'Failed to connect to Go backend');
      })
      .finally(() => {
        if (alive) setBusy(false);
      });

    return () => {
      alive = false;
    };
  }, []);

  useEffect(() => {
    return () => {
      pollAbortRef.current?.abort();
      if (pulseTimerRef.current !== null) {
        window.clearTimeout(pulseTimerRef.current);
      }
    };
  }, []);

  const handleApiError = useCallback(
    async (err: unknown, fallback: string) => {
      if ((err as Error).name === 'AbortError') return;
      if (err instanceof ApiClientError && err.status === 409 && activePlan) {
        setErrorMsg('Event was updated elsewhere (409 Version Conflict). Refreshed latest data.');
        const latest = await getPlan(activePlan.id);
        await syncPlan(latest);
        return;
      }
      if (err instanceof ApiClientError && err.status === 422 && err.validation) {
        setValidation(err.validation);
        setErrorMsg(
          err.infeasibilityReasons?.[0] ?? err.message ?? 'Plan constraints are infeasible.',
        );
        setStage('validation');
        return;
      }
      setErrorMsg(err instanceof Error ? err.message : fallback);
    },
    [activePlan, syncPlan],
  );

  const monitorJob = useCallback(
    async (
      jobId: string,
      planId: string,
      opts?: { addedGuestIds?: string[]; preserveHighlights?: boolean; jumpToResults?: boolean },
    ) => {
      pollAbortRef.current?.abort();
      const controller = new AbortController();
      pollAbortRef.current = controller;

      const finalJob = await pollJobUntilDone(
        jobId,
        (progressJob) => {
          setActiveJob(progressJob);
        },
        controller.signal,
      );

      setActiveJob(finalJob);
      if (finalJob.status === 'failed') {
        throw new Error(finalJob.errorMessage || 'Solve job failed');
      }

      const [updatedPlan, , report] = await Promise.all([
        getPlan(planId),
        refreshPlansList(),
        validatePlan(planId),
      ]);
      setActivePlan(updatedPlan);
      setValidation(report);
      setLastDurationMs(finalJob.metrics?.executionTimeMs ?? null);

      if (opts?.preserveHighlights) {
        const moved = new Set<string>(
          (updatedPlan.disruption?.movedGuests ?? []).map((m) => m.guestId),
        );
        const added = new Set<string>(opts.addedGuestIds ?? []);
        setMovedGuestIds(moved);
        setNewGuestIds(added);
        if (moved.size > 0 || added.size > 0) {
          triggerPulseWindow();
        }
      } else {
        setMovedGuestIds(new Set());
        setNewGuestIds(new Set());
        setPulseHighlights(false);
      }

      if (opts?.jumpToResults) {
        setStage('results');
      }

      return updatedPlan;
    },
    [refreshPlansList, triggerPulseWindow],
  );

  const handleCreateRealEvent = async (name: string) => {
    const trimmed = name.trim();
    if (!trimmed) {
      setErrorMsg('Please enter an event name.');
      return;
    }
    setErrorMsg(null);
    setBusy(true);
    try {
      const created = await createPlan({
        name: trimmed,
        settings: {
          seniorAvoidDraught: true,
          familyGroupingMode: 'soft',
        },
        guests: [],
        groups: [],
        tables: [],
        constraints: [],
      });
      setNewEventName('');
      setNewEventModalOpen(false);
      setActiveJob(null);
      setLastDurationMs(null);
      setMovedGuestIds(new Set());
      setNewGuestIds(new Set());
      setDrawerOpen(false);
      await syncPlan(created);
      setStage('event');
    } catch (err) {
      await handleApiError(err, 'Failed to create event');
    } finally {
      setBusy(false);
    }
  };

  const handleSelectPlan = async (planId: string) => {
    if (!planId || busy) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const full = await getPlan(planId);
      setActivePlan(full);
      setActiveJob(null);
      setLastDurationMs(full.metrics?.executionTimeMs ?? null);
      setMovedGuestIds(new Set());
      setNewGuestIds(new Set());
      setDrawerOpen(false);
      const report = await validatePlan(full.id);
      setValidation(report);
      setStage(Object.keys(full.assignments ?? {}).length > 0 ? 'results' : 'event');
    } catch (err) {
      await handleApiError(err, 'Failed to load event');
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteActivePlan = async () => {
    if (!activePlan || busy) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      await deletePlan(activePlan.id);
      const list = await refreshPlansList();
      setActiveJob(null);
      setLastDurationMs(null);
      setDrawerOpen(false);
      if (list.length > 0) {
        const next = await getPlan(list[0].id);
        setActivePlan(next);
        const report = await validatePlan(next.id);
        setValidation(report);
        setStage(Object.keys(next.assignments ?? {}).length > 0 ? 'results' : 'event');
      } else {
        setActivePlan(null);
        setValidation(null);
        setStage('event');
      }
    } catch (err) {
      await handleApiError(err, 'Failed to delete event');
    } finally {
      setBusy(false);
    }
  };

  const handleLoadDemo = async (guestCount: number, tableCapacity: number) => {
    setErrorMsg(null);
    setBusy(true);
    setDrawerOpen(false);
    setMovedGuestIds(new Set());
    setNewGuestIds(new Set());
    try {
      const budgetMs = computeBudgetMs(guestCount);
      const seeded = await seedPlan({
        name: `Demo Reception (${guestCount} Guests)`,
        guestCount,
        tableCapacity,
        autoSolve: true,
        timeBudgetMs: budgetMs,
      });
      setDemoModalOpen(false);
      setActivePlan(seeded.plan);
      if (seeded.job) setActiveJob(seeded.job);
      await refreshPlansList();
      if (seeded.jobId) {
        await monitorJob(seeded.jobId, seeded.planId, {
          preserveHighlights: false,
          jumpToResults: true,
        });
      }
    } catch (err) {
      await handleApiError(err, 'Failed to load demo data');
    } finally {
      setBusy(false);
    }
  };

  const handleRenameEvent = async (name: string) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const updated = await updatePlan(activePlan.id, {
        expectedVersion: activePlan.version,
        name,
      });
      await syncPlan(updated);
    } catch (err) {
      await handleApiError(err, 'Failed to rename event');
    } finally {
      setBusy(false);
    }
  };

  const handleSaveGuest = async (
    guestDraft: Omit<Guest, 'id'> & { id?: string },
    newFamilyName?: string,
  ) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      let currentPlan = activePlan;
      let resolvedGroupId = guestDraft.groupId;

      if (newFamilyName) {
        const grpResp = await addGroup(currentPlan.id, {
          group: { name: newFamilyName, priority: 1 },
          expectedVersion: currentPlan.version,
        });
        currentPlan = grpResp.plan;
        resolvedGroupId = grpResp.group.id;
      }

      const payload: Guest = {
        ...guestDraft,
        id: guestDraft.id ?? '',
        groupId: resolvedGroupId,
      };

      const saved = guestDraft.id
        ? await updateGuest(currentPlan.id, guestDraft.id, payload, currentPlan.version)
        : await addGuest(currentPlan.id, payload, currentPlan.version);

      await syncPlan(saved.plan);
    } catch (err) {
      await handleApiError(err, 'Failed to save guest');
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteGuest = async (guestId: string) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const updated = await deleteGuest(activePlan.id, guestId, activePlan.version);
      await syncPlan(updated);
    } catch (err) {
      await handleApiError(err, 'Failed to delete guest');
    } finally {
      setBusy(false);
    }
  };

  const handleSaveGroup = async (payload: {
    group: Omit<Group, 'id'> & { id?: string };
    members?: Array<Partial<Guest> & { name: string }>;
  }) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const resp = payload.group.id
        ? await updateGroup(
            activePlan.id,
            payload.group.id,
            payload.group as Group,
            activePlan.version,
          )
        : await addGroup(activePlan.id, {
            group: payload.group,
            members: payload.members,
            expectedVersion: activePlan.version,
          });
      await syncPlan(resp.plan);
    } catch (err) {
      await handleApiError(err, 'Failed to save family/group');
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteGroup = async (groupId: string) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const updated = await deleteGroup(activePlan.id, groupId, activePlan.version);
      await syncPlan(updated);
    } catch (err) {
      await handleApiError(err, 'Failed to delete family/group');
    } finally {
      setBusy(false);
    }
  };

  const handleToggleGroupStrict = async (group: Group) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const resp = await updateGroup(
        activePlan.id,
        group.id,
        { ...group, strictTogether: !group.strictTogether },
        activePlan.version,
      );
      await syncPlan(resp.plan);
    } catch (err) {
      await handleApiError(err, 'Failed to update family rule');
    } finally {
      setBusy(false);
    }
  };

  const handleImportCSV = async (rows: ResolvedCSVImportItem[]) => {
    if (!activePlan || rows.length === 0) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const existingGroupByName = new Map(
        activePlan.groups.map((g) => [g.name.trim().toLowerCase(), g.id]),
      );
      const newGroups: Group[] = [];
      const tempToServerId = new Map<string, string>();
      rows.forEach((r, i) => {
        tempToServerId.set(r.tempId, `gst_csv_${Date.now().toString(36)}_${i}`);
      });

      const remap = (id: string) => tempToServerId.get(id) ?? id;

      const guestsToCreate: Array<Partial<Guest> & { name: string }> = rows.map((r) => {
        let groupId: string | undefined;
        if (r.familyName) {
          const key = r.familyName.trim().toLowerCase();
          groupId = existingGroupByName.get(key);
          if (!groupId) {
            groupId = `grp_csv_${Date.now().toString(36)}_${newGroups.length}`;
            existingGroupByName.set(key, groupId);
            newGroups.push({ id: groupId, name: r.familyName.trim(), priority: 1 });
          }
        }
        const serverId = tempToServerId.get(r.tempId)!;
        const mustSitWith = r.mustSitWithIds
          .map(remap)
          .filter((id) => id && id !== serverId);
        const mustSeparateFrom = r.mustSeparateFromIds
          .map(remap)
          .filter((id) => id && id !== serverId);

        return {
          id: serverId,
          name: r.name,
          groupId,
          ageCategory: r.ageCategory,
          isSenior: r.ageCategory === 'senior',
          requiresWheelchair: r.wheelchairRequired,
          specialAssistance: r.specialAssistance || undefined,
          avoidDraught: r.avoidDraught,
          preferredZone: r.preferredZone || undefined,
          mustSitWith: mustSitWith.length > 0 ? mustSitWith : undefined,
          mustSeparateFrom: mustSeparateFrom.length > 0 ? mustSeparateFrom : undefined,
          notes: r.finalNotes || undefined,
        };
      });

      const resp = await addGuestsBulk(activePlan.id, {
        guests: guestsToCreate,
        groups: newGroups.length > 0 ? newGroups : undefined,
        expectedVersion: activePlan.version,
      });
      await syncPlan(resp.plan);
    } catch (err) {
      await handleApiError(err, 'Failed to import CSV guests');
    } finally {
      setBusy(false);
    }
  };

  const handleSaveTable = async (tableDraft: Omit<Table, 'id'> & { id?: string }) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const resp = tableDraft.id
        ? await updateTable(
            activePlan.id,
            tableDraft.id,
            tableDraft as Table,
            activePlan.version,
          )
        : await addTable(activePlan.id, tableDraft, activePlan.version);
      await syncPlan(resp.plan);
    } catch (err) {
      await handleApiError(err, 'Failed to save table');
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteTable = async (tableId: string) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const updated = await deleteTable(activePlan.id, tableId, activePlan.version);
      await syncPlan(updated);
    } catch (err) {
      await handleApiError(err, 'Failed to delete table');
    } finally {
      setBusy(false);
    }
  };

  const handleUpdateSettings = async (settings: PlanSettings) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const updated = await updatePlan(activePlan.id, {
        expectedVersion: activePlan.version,
        settings,
      });
      await syncPlan(updated);
    } catch (err) {
      await handleApiError(err, 'Failed to update seating policies');
    } finally {
      setBusy(false);
    }
  };

  const handleAddConstraint = async (constraint: Constraint) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const resp = await addConstraint(activePlan.id, constraint, activePlan.version);
      await syncPlan(resp.plan);
    } catch (err) {
      await handleApiError(err, 'Failed to add seating rule');
    } finally {
      setBusy(false);
    }
  };

  const handleToggleConstraint = async (constraint: Constraint) => {
    if (!activePlan || !constraint.id) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const resp = await updateConstraint(
        activePlan.id,
        constraint.id,
        { ...constraint, active: constraint.active === false },
        activePlan.version,
      );
      await syncPlan(resp.plan);
    } catch (err) {
      await handleApiError(err, 'Failed to update rule');
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteConstraint = async (constraintId: string) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const updated = await deleteConstraint(activePlan.id, constraintId, activePlan.version);
      await syncPlan(updated);
    } catch (err) {
      await handleApiError(err, 'Failed to delete rule');
    } finally {
      setBusy(false);
    }
  };

  const handleApplyNotes = async (opts: { constraintIds: string[]; applyWheelchair: boolean }) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const res = await interpretNotes(activePlan.id, {
        apply: true,
        constraintIds: opts.constraintIds,
        applyWheelchair: opts.applyWheelchair,
        expectedVersion: activePlan.version,
      });
      if (res.plan) {
        await syncPlan(res.plan);
      }
    } catch (err) {
      await handleApiError(err, 'Failed to apply interpreted notes');
    } finally {
      setBusy(false);
    }
  };

  const handleAcknowledgeNote = async (guestId: string, sourceText: string) => {
    if (!activePlan) return null;
    setErrorMsg(null);
    setBusy(true);
    try {
      const res = await interpretNotes(activePlan.id, {
        acknowledge: [{ guestId, sourceText }],
        expectedVersion: activePlan.version,
      });
      if (res.plan) {
        await syncPlan(res.plan);
      }
      return res;
    } catch (err) {
      await handleApiError(err, 'Failed to acknowledge note');
      return null;
    } finally {
      setBusy(false);
    }
  };

  const handleGenerateSeating = async (opts: { mode: SolveMode; timeBudgetMs: number }) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const job = await solvePlan(activePlan.id, {
        mode: opts.mode,
        expectedVersion: activePlan.version,
        timeBudgetMs: opts.timeBudgetMs,
      });
      setActiveJob(job);
      await monitorJob(job.jobId, activePlan.id, {
        preserveHighlights: opts.mode === 'minimal_disruption',
        jumpToResults: true,
      });
    } catch (err) {
      await handleApiError(err, 'Failed to generate seating plan');
    } finally {
      setBusy(false);
    }
  };

  const handleSubmitRSVP = async (payload: {
    guests: Guest[];
    groups?: Group[];
    constraints?: Constraint[];
  }) => {
    if (!activePlan) return;
    setErrorMsg(null);
    setBusy(true);
    try {
      const budgetMs = computeBudgetMs(activePlan.guests.length + payload.guests.length);
      const resp = await submitRSVP(activePlan.id, {
        expectedVersion: activePlan.version,
        guests: payload.guests,
        groups: payload.groups,
        constraints: payload.constraints,
        timeBudgetMs: budgetMs,
      });
      setRsvpOpen(false);
      setActivePlan(resp.plan);
      setActiveJob(resp.job);
      const addedIds = payload.guests.map((g) => g.id);
      await monitorJob(resp.jobId, activePlan.id, {
        addedGuestIds: addedIds,
        preserveHighlights: true,
        jumpToResults: true,
      });
    } catch (err) {
      setRsvpOpen(false);
      await handleApiError(err, 'Failed to submit last-minute RSVP');
    } finally {
      setBusy(false);
    }
  };

  const handleSelectStage = (next: WorkflowStage) => {
    setStage(next);
    if (next === 'validation' && activePlan) {
      void runValidation(activePlan.id);
    }
  };

  const openInspector = (mode: InspectorMode) => {
    setDrawerTab(mode);
    setDrawerOpen(true);
  };

  const openTableInspector = (tableId: string) => {
    setSelectedTableId(tableId);
    setDrawerTab('table');
    setDrawerOpen(true);
  };

  const activeVersion = useMemo(() => activePlan?.version, [activePlan?.version]);
  const hasResults = Boolean(activePlan && Object.keys(activePlan.assignments ?? {}).length > 0);
  const activeRuleCount = useMemo(
    () => (activePlan?.constraints ?? []).filter((c) => c.active !== false).length,
    [activePlan?.constraints],
  );

  return (
    <>
      <div className="ambient-canvas" aria-hidden="true" />

      <main className="app-shell">
        <TopControlBar
          plans={plans}
          activePlanId={activePlan?.id ?? null}
          activePlanIsDemo={activePlan?.isDemo}
          activeVersion={activeVersion}
          activeJob={activeJob}
          lastDurationMs={lastDurationMs}
          busy={busy}
          onSelectPlan={(id) => void handleSelectPlan(id)}
          onNewEvent={() => setNewEventModalOpen(true)}
          onOpenDemoModal={() => setDemoModalOpen(true)}
          onDeleteActivePlan={() => void handleDeleteActivePlan()}
        />

        {errorMsg && (
          <div className="glass-card alert-banner alert-rose" role="alert">
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <AlertCircle size={16} />
              <span>{errorMsg}</span>
            </div>
            <button
              type="button"
              className="icon-btn"
              style={{ width: 28, height: 28 }}
              onClick={() => setErrorMsg(null)}
              aria-label="Dismiss error"
            >
              <X size={14} />
            </button>
          </div>
        )}

        {!activePlan ? (
          <section className="glass-card welcome-card">
            <h2 style={{ margin: 0, fontSize: '1.45rem', fontWeight: 700, letterSpacing: '-0.02em' }}>
              Create Your Wedding Seating Event
            </h2>
            <p style={{ margin: '8px 0 22px', color: 'var(--ink-secondary)', maxWidth: 560 }}>
              Enter your real guest names, configure individual tables with accessibility and zone traits, set hard and soft seating rules, and run the constraint solver.
            </p>

            <form
              className="welcome-form"
              onSubmit={(e) => {
                e.preventDefault();
                void handleCreateRealEvent(newEventName);
              }}
            >
              <input
                type="text"
                className="text-input"
                placeholder="Event name (e.g., Meera & Kabir Reception)"
                aria-label="Event name"
                value={newEventName}
                onChange={(e) => setNewEventName(e.target.value)}
                autoFocus
              />
              <button type="submit" className="btn btn-primary" disabled={busy}>
                <FolderPlus size={16} />
                <span>Create Event</span>
              </button>
            </form>

            <div className="demo-divider-box">
              <div style={{ fontSize: '0.8rem', color: 'var(--ink-secondary)' }}>
                <strong>Optional hackathon demo:</strong> Load synthetic sample data into a separate demo event. Real events never load demo data automatically.
              </div>
              <button
                type="button"
                className="btn btn-glass"
                disabled={busy}
                onClick={() => setDemoModalOpen(true)}
              >
                <FlaskConical size={15} />
                <span>Load Demo Data</span>
              </button>
            </div>
          </section>
        ) : (
          <>
            <StageStepper
              activeStage={stage}
              onSelectStage={handleSelectStage}
              guestCount={activePlan.guests.length}
              tableCount={activePlan.tables.length}
              ruleCount={activeRuleCount}
              hasErrors={Boolean(validation && validation.errors.length > 0)}
              canSolve={Boolean(validation?.canSolve)}
              hasResults={hasResults}
              disabled={busy}
            />

            {stage === 'event' && (
              <GuestManager
                key={activePlan.id}
                plan={activePlan}
                busy={busy}
                onRenameEvent={handleRenameEvent}
                onSaveGuest={handleSaveGuest}
                onDeleteGuest={handleDeleteGuest}
                onSaveGroup={handleSaveGroup}
                onDeleteGroup={handleDeleteGroup}
                onToggleGroupStrict={handleToggleGroupStrict}
                onImportCSV={handleImportCSV}
                onNext={() => handleSelectStage('tables')}
              />
            )}

            {stage === 'tables' && (
              <TableManager
                plan={activePlan}
                busy={busy}
                onSaveTable={handleSaveTable}
                onDeleteTable={handleDeleteTable}
                onBack={() => handleSelectStage('event')}
                onNext={() => handleSelectStage('rules')}
              />
            )}

            {stage === 'rules' && (
              <SeatingRulesManager
                plan={activePlan}
                busy={busy}
                onUpdateSettings={handleUpdateSettings}
                onAddConstraint={handleAddConstraint}
                onToggleConstraint={handleToggleConstraint}
                onDeleteConstraint={handleDeleteConstraint}
                onScanNotes={() => interpretNotes(activePlan.id, { apply: false })}
                onApplyNotes={handleApplyNotes}
                onAcknowledgeNote={handleAcknowledgeNote}
                onBack={() => handleSelectStage('tables')}
                onNext={() => handleSelectStage('validation')}
              />
            )}

            {stage === 'validation' && (
              <ValidationStage
                report={validation}
                loading={validating}
                onRefresh={async () => {
                  await runValidation(activePlan.id);
                }}
                onJumpToStage={handleSelectStage}
                onNext={() => handleSelectStage('generate')}
              />
            )}

            {stage === 'generate' && (
              <GenerateStage
                plan={activePlan}
                validation={validation}
                activeJob={activeJob}
                busy={busy}
                onGenerate={handleGenerateSeating}
                onBack={() => handleSelectStage('validation')}
              />
            )}

            {stage === 'results' && (
              <section className="stage-stack">
                <div className="glass-card toolbar-card">
                  <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 10 }}>
                    <strong>{activePlan.name}</strong>
                    {activePlan.isDemo && <span className="tag tag-warm">Demo Data</span>}
                    {activePlan.metrics && !activePlan.metrics.feasible && (
                      <span className="tag tag-hard">Infeasible</span>
                    )}
                  </div>
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
                    <button type="button" className="btn btn-glass" onClick={() => handleSelectStage('event')}>
                      <Edit3 size={14} />
                      <span>Edit Guests</span>
                    </button>
                    <button type="button" className="btn btn-glass" onClick={() => handleSelectStage('tables')}>
                      <Edit3 size={14} />
                      <span>Edit Tables</span>
                    </button>
                    <button type="button" className="btn btn-glass" onClick={() => handleSelectStage('rules')}>
                      <Edit3 size={14} />
                      <span>Edit Rules</span>
                    </button>
                    <button
                      type="button"
                      className="btn btn-glass"
                      disabled={busy || !validation?.canSolve}
                      onClick={() =>
                        void handleGenerateSeating({
                          mode: hasResults ? 'minimal_disruption' : 'initial',
                          timeBudgetMs: computeBudgetMs(activePlan.guests.length),
                        })
                      }
                    >
                      <RefreshCw size={14} />
                      <span>Re-solve</span>
                    </button>
                    <button
                      type="button"
                      className="btn btn-amber"
                      disabled={busy}
                      onClick={() => setRsvpOpen(true)}
                    >
                      <UserPlus size={14} />
                      <span>Add Last-Minute RSVP</span>
                    </button>
                  </div>
                </div>

                {activePlan.infeasibilityReasons && activePlan.infeasibilityReasons.length > 0 && (
                  <div className="glass-card alert-banner alert-rose" role="alert">
                    <div>
                      <strong>Infeasibility detected:</strong>{' '}
                      {activePlan.infeasibilityReasons.join(' • ')}
                    </div>
                  </div>
                )}

                <MetricsStrip plan={activePlan} onInspect={openInspector} />

                {hasResults ? (
                  <TableGrid
                    plan={activePlan}
                    movedGuestIds={movedGuestIds}
                    newGuestIds={newGuestIds}
                    pulseHighlights={pulseHighlights}
                    onSelectTable={openTableInspector}
                  />
                ) : (
                  <div className="glass-card empty-state">
                    <p style={{ margin: '0 0 12px' }}>No seating plan has been generated for this event yet.</p>
                    <button type="button" className="btn btn-primary" onClick={() => handleSelectStage('validation')}>
                      Run Validation &amp; Generate Seating
                    </button>
                  </div>
                )}
              </section>
            )}
          </>
        )}
      </main>

      {newEventModalOpen && (
        <div className="backdrop-blur-overlay modal-center" role="dialog" aria-modal="true" aria-label="Create New Event">
          <div className="glass-modal">
            <div className="modal-header">
              <div>
                <h2 style={{ margin: 0, fontSize: '1.15rem', fontWeight: 700 }}>Create New Event</h2>
                <p style={{ margin: '4px 0 0', fontSize: '0.8rem', color: 'var(--ink-secondary)' }}>
                  Starts a blank real event with zero placeholder or demo guests.
                </p>
              </div>
              <button type="button" className="icon-btn" onClick={() => setNewEventModalOpen(false)} aria-label="Close modal">
                <X size={16} />
              </button>
            </div>
            <form
              className="form-stack"
              onSubmit={(e) => {
                e.preventDefault();
                void handleCreateRealEvent(newEventName);
              }}
            >
              <div>
                <label className="form-label" htmlFor="modal-event-name">Event Name *</label>
                <input
                  id="modal-event-name"
                  type="text"
                  className="text-input"
                  placeholder="e.g., Wedding Reception"
                  value={newEventName}
                  onChange={(e) => setNewEventName(e.target.value)}
                  autoFocus
                />
              </div>
              <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
                <button type="button" className="btn btn-glass" onClick={() => setNewEventModalOpen(false)}>
                  Cancel
                </button>
                <button type="submit" className="btn btn-primary" disabled={busy}>
                  <FolderPlus size={15} />
                  <span>Create Event</span>
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {demoModalOpen && (
        <DemoDataModal
          submitting={busy}
          onClose={() => setDemoModalOpen(false)}
          onLoad={(g, c) => void handleLoadDemo(g, c)}
        />
      )}

      {rsvpOpen && activePlan && (
        <AddRSVPModal
          plan={activePlan}
          submitting={busy}
          onClose={() => setRsvpOpen(false)}
          onSubmit={handleSubmitRSVP}
        />
      )}

      {drawerOpen && activePlan && (
        <InspectorDrawer
          plan={activePlan}
          tab={drawerTab}
          selectedTableId={selectedTableId}
          movedGuestIds={movedGuestIds}
          newGuestIds={newGuestIds}
          onChangeTab={setDrawerTab}
          onSelectTable={openTableInspector}
          onClose={() => setDrawerOpen(false)}
        />
      )}
    </>
  );
}

export default App;
