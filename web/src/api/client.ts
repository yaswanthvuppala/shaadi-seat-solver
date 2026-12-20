import type {
  Constraint,
  CreatePlanRequest,
  Group,
  Guest,
  NoteInterpretationResult,
  PlanMetricsResponse,
  PlanSummary,
  RSVPRequest,
  RSVPResponse,
  SeatingPlan,
  SeedRequest,
  SeedResponse,
  SolveJob,
  SolveMode,
  Table,
  UpdatePlanRequest,
  ValidationReport,
} from '../types/domain';

const API_BASE = (import.meta.env.VITE_API_BASE_URL as string | undefined)?.replace(/\/$/, '') ?? '';

export class ApiClientError extends Error {
  status: number;
  code: string;
  field?: string;
  validation?: ValidationReport;
  infeasibilityReasons?: string[];

  constructor(
    status: number,
    code: string,
    message: string,
    field?: string,
    validation?: ValidationReport,
    infeasibilityReasons?: string[],
  ) {
    super(message);
    this.name = 'ApiClientError';
    this.status = status;
    this.code = code;
    this.field = field;
    this.validation = validation;
    this.infeasibilityReasons = infeasibilityReasons;
  }
}

async function requestJSON<T>(path: string, init?: RequestInit): Promise<T> {
  const resp = await fetch(`${API_BASE}${path}`, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });

  const text = await resp.text();
  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      if (!resp.ok) {
        throw new ApiClientError(resp.status, 'HTTP_ERROR', text || resp.statusText);
      }
      throw new ApiClientError(resp.status, 'INVALID_JSON', 'Invalid JSON returned by server');
    }
  }

  if (!resp.ok) {
    const bodyObj = parsed as {
      error?: { code?: string; message?: string; field?: string };
      validation?: ValidationReport;
      infeasibilityReasons?: string[];
    } | null;
    const errObj = bodyObj?.error;
    throw new ApiClientError(
      resp.status,
      errObj?.code ?? 'API_ERROR',
      errObj?.message ?? `Request failed (${resp.status})`,
      errObj?.field,
      bodyObj?.validation,
      bodyObj?.infeasibilityReasons,
    );
  }

  return parsed as T;
}

export async function listPlans(signal?: AbortSignal): Promise<PlanSummary[]> {
  const res = await requestJSON<{ plans: PlanSummary[] }>('/api/plans', { signal });
  return res.plans ?? [];
}

export async function getPlan(planId: string, signal?: AbortSignal): Promise<SeatingPlan> {
  return requestJSON<SeatingPlan>(`/api/plans/${encodeURIComponent(planId)}`, { signal });
}

export async function createPlan(req: CreatePlanRequest, signal?: AbortSignal): Promise<SeatingPlan> {
  return requestJSON<SeatingPlan>('/api/plans', {
    method: 'POST',
    body: JSON.stringify(req),
    signal,
  });
}

export async function updatePlan(
  planId: string,
  req: UpdatePlanRequest,
  signal?: AbortSignal,
): Promise<SeatingPlan> {
  return requestJSON<SeatingPlan>(`/api/plans/${encodeURIComponent(planId)}`, {
    method: 'PUT',
    body: JSON.stringify(req),
    signal,
  });
}

export async function deletePlan(planId: string, signal?: AbortSignal): Promise<void> {
  await requestJSON<void>(`/api/plans/${encodeURIComponent(planId)}`, {
    method: 'DELETE',
    signal,
  });
}

function versionHeader(expectedVersion?: number): Record<string, string> {
  return expectedVersion !== undefined ? { 'If-Match': `"${expectedVersion}"` } : {};
}

export async function addGuest(
  planId: string,
  guest: Partial<Guest> & { name: string },
  expectedVersion?: number,
): Promise<{ guest: Guest; plan: SeatingPlan }> {
  return requestJSON(`/api/plans/${encodeURIComponent(planId)}/guests`, {
    method: 'POST',
    headers: versionHeader(expectedVersion),
    body: JSON.stringify(guest),
  });
}

export async function addGuestsBulk(
  planId: string,
  payload: { guests: Array<Partial<Guest> & { name: string }>; groups?: Group[]; expectedVersion?: number },
): Promise<{ added: Guest[]; count: number; plan: SeatingPlan }> {
  return requestJSON(`/api/plans/${encodeURIComponent(planId)}/guests/bulk`, {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export async function updateGuest(
  planId: string,
  guestId: string,
  guest: Guest,
  expectedVersion?: number,
): Promise<{ guest: Guest; plan: SeatingPlan }> {
  return requestJSON(
    `/api/plans/${encodeURIComponent(planId)}/guests/${encodeURIComponent(guestId)}`,
    {
      method: 'PUT',
      headers: versionHeader(expectedVersion),
      body: JSON.stringify(guest),
    },
  );
}

export async function deleteGuest(
  planId: string,
  guestId: string,
  expectedVersion?: number,
): Promise<SeatingPlan> {
  return requestJSON(
    `/api/plans/${encodeURIComponent(planId)}/guests/${encodeURIComponent(guestId)}`,
    {
      method: 'DELETE',
      headers: versionHeader(expectedVersion),
    },
  );
}

export async function addGroup(
  planId: string,
  payload: {
    group: Partial<Group> & { name: string };
    memberIds?: string[];
    members?: Array<Partial<Guest> & { name: string }>;
    expectedVersion?: number;
  },
): Promise<{ group: Group; plan: SeatingPlan }> {
  return requestJSON(`/api/plans/${encodeURIComponent(planId)}/groups`, {
    method: 'POST',
    body: JSON.stringify(payload),
  });
}

export async function updateGroup(
  planId: string,
  groupId: string,
  group: Group,
  expectedVersion?: number,
): Promise<{ group: Group; plan: SeatingPlan }> {
  return requestJSON(
    `/api/plans/${encodeURIComponent(planId)}/groups/${encodeURIComponent(groupId)}`,
    {
      method: 'PUT',
      headers: versionHeader(expectedVersion),
      body: JSON.stringify(group),
    },
  );
}

export async function deleteGroup(
  planId: string,
  groupId: string,
  expectedVersion?: number,
): Promise<SeatingPlan> {
  return requestJSON(
    `/api/plans/${encodeURIComponent(planId)}/groups/${encodeURIComponent(groupId)}`,
    {
      method: 'DELETE',
      headers: versionHeader(expectedVersion),
    },
  );
}

export async function addTable(
  planId: string,
  table: Partial<Table> & { label: string; capacity: number },
  expectedVersion?: number,
): Promise<{ table: Table; plan: SeatingPlan }> {
  return requestJSON(`/api/plans/${encodeURIComponent(planId)}/tables`, {
    method: 'POST',
    headers: versionHeader(expectedVersion),
    body: JSON.stringify(table),
  });
}

export async function updateTable(
  planId: string,
  tableId: string,
  table: Table,
  expectedVersion?: number,
): Promise<{ table: Table; plan: SeatingPlan }> {
  return requestJSON(
    `/api/plans/${encodeURIComponent(planId)}/tables/${encodeURIComponent(tableId)}`,
    {
      method: 'PUT',
      headers: versionHeader(expectedVersion),
      body: JSON.stringify(table),
    },
  );
}

export async function deleteTable(
  planId: string,
  tableId: string,
  expectedVersion?: number,
): Promise<SeatingPlan> {
  return requestJSON(
    `/api/plans/${encodeURIComponent(planId)}/tables/${encodeURIComponent(tableId)}`,
    {
      method: 'DELETE',
      headers: versionHeader(expectedVersion),
    },
  );
}

export async function addConstraint(
  planId: string,
  constraint: Constraint,
  expectedVersion?: number,
): Promise<{ constraint: Constraint; plan: SeatingPlan }> {
  return requestJSON(`/api/plans/${encodeURIComponent(planId)}/constraints`, {
    method: 'POST',
    headers: versionHeader(expectedVersion),
    body: JSON.stringify(constraint),
  });
}

export async function updateConstraint(
  planId: string,
  constraintId: string,
  constraint: Constraint,
  expectedVersion?: number,
): Promise<{ constraint: Constraint; plan: SeatingPlan }> {
  return requestJSON(
    `/api/plans/${encodeURIComponent(planId)}/constraints/${encodeURIComponent(constraintId)}`,
    {
      method: 'PUT',
      headers: versionHeader(expectedVersion),
      body: JSON.stringify(constraint),
    },
  );
}

export async function deleteConstraint(
  planId: string,
  constraintId: string,
  expectedVersion?: number,
): Promise<SeatingPlan> {
  return requestJSON(
    `/api/plans/${encodeURIComponent(planId)}/constraints/${encodeURIComponent(constraintId)}`,
    {
      method: 'DELETE',
      headers: versionHeader(expectedVersion),
    },
  );
}

export async function validatePlan(planId: string, signal?: AbortSignal): Promise<ValidationReport> {
  return requestJSON<ValidationReport>(`/api/plans/${encodeURIComponent(planId)}/validate`, {
    method: 'POST',
    signal,
  });
}

export async function interpretNotes(
  planId: string,
  opts?: {
    apply?: boolean;
    constraintIds?: string[];
    applyWheelchair?: boolean;
    acknowledge?: Array<{ guestId: string; sourceText: string }>;
    expectedVersion?: number;
  },
): Promise<NoteInterpretationResult> {
  return requestJSON<NoteInterpretationResult>(
    `/api/plans/${encodeURIComponent(planId)}/interpret-notes`,
    {
      method: 'POST',
      body: JSON.stringify(opts ?? {}),
    },
  );
}

export async function getPlanMetrics(planId: string): Promise<PlanMetricsResponse> {
  return requestJSON<PlanMetricsResponse>(`/api/plans/${encodeURIComponent(planId)}/metrics`);
}

export async function seedPlan(req: SeedRequest, signal?: AbortSignal): Promise<SeedResponse> {
  return requestJSON<SeedResponse>('/api/seed', {
    method: 'POST',
    body: JSON.stringify(req),
    signal,
  });
}

export async function solvePlan(
  planId: string,
  opts: { mode?: SolveMode; expectedVersion?: number; timeBudgetMs?: number },
  signal?: AbortSignal,
): Promise<SolveJob> {
  return requestJSON<SolveJob>(`/api/plans/${encodeURIComponent(planId)}/solve`, {
    method: 'POST',
    body: JSON.stringify(opts),
    signal,
  });
}

export async function submitRSVP(
  planId: string,
  req: RSVPRequest,
  signal?: AbortSignal,
): Promise<RSVPResponse> {
  return requestJSON<RSVPResponse>(`/api/plans/${encodeURIComponent(planId)}/rsvp`, {
    method: 'POST',
    body: JSON.stringify(req),
    signal,
  });
}

export async function getJob(jobId: string, signal?: AbortSignal): Promise<SolveJob> {
  return requestJSON<SolveJob>(`/api/jobs/${encodeURIComponent(jobId)}`, { signal });
}

export async function pollJobUntilDone(
  jobId: string,
  onProgress?: (job: SolveJob) => void,
  signal?: AbortSignal,
): Promise<SolveJob> {
  while (true) {
    if (signal?.aborted) {
      throw new DOMException('Polling aborted', 'AbortError');
    }
    const job = await getJob(jobId, signal);
    onProgress?.(job);
    if (job.status === 'completed' || job.status === 'failed') {
      return job;
    }
    await new Promise<void>((resolve, reject) => {
      const timer = setTimeout(() => {
        signal?.removeEventListener('abort', onAbort);
        resolve();
      }, 140);
      const onAbort = () => {
        clearTimeout(timer);
        reject(new DOMException('Polling aborted', 'AbortError'));
      };
      signal?.addEventListener('abort', onAbort, { once: true });
    });
  }
}
