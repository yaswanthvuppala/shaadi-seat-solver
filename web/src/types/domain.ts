export type TableZone = 'standard' | 'neutral' | 'vip' | 'warm' | 'dancefloor' | 'near-door';

export type AgeCategory = 'adult' | 'child' | 'senior';

export type FamilyGroupingMode = 'soft' | 'strict';

export interface PlanSettings {
  seniorAvoidDraught: boolean;
  familyGroupingMode: FamilyGroupingMode;
}

export type ConstraintType =
  | 'must_separate'
  | 'keep_together'
  | 'pin_table'
  | 'avoid_draught'
  | 'prefer_zone';

export type Severity = 'hard' | 'soft';

export type SolveMode = 'initial' | 'minimal_disruption';

export type JobStatus = 'queued' | 'running' | 'completed' | 'failed';

export interface Guest {
  id: string;
  name: string;
  groupId?: string;
  ageCategory?: AgeCategory;
  requiresWheelchair: boolean;
  specialAssistance?: string;
  avoidDraught?: boolean;
  isSenior: boolean;
  preferredZone?: TableZone;
  pinnedTableId?: string;
  mustSitWith?: string[];
  mustSeparateFrom?: string[];
  notes?: string;
  acknowledgedNotes?: string[];
  isNewRsvp?: boolean;
  tags?: string[];
}

export interface Group {
  id: string;
  name: string;
  side?: string;
  priority?: number;
  color?: string;
  strictTogether?: boolean;
}

export interface Table {
  id: string;
  label: string;
  capacity: number;
  zone: TableZone;
  wheelchairAccessible: boolean;
  nearDoorOrDraught: boolean;
  nearDoor?: boolean;
  draughtExposed?: boolean;
  notes?: string;
  properties?: string[];
  sortOrder?: number;
}

export interface Constraint {
  id?: string;
  type: ConstraintType;
  severity?: Severity;
  weight?: number;
  guestIds: string[];
  tableId?: string;
  zone?: TableZone;
  reason?: string;
  source?: string;
  active?: boolean;
}

export interface InterpretedNote {
  id: string;
  guestId?: string;
  guestName?: string;
  sourceText: string;
  status: 'applied' | 'suggested' | 'already_applied' | 'acknowledged' | 'unsupported';
  summary: string;
  constraintId?: string;
}

export interface NoteInterpretationResult {
  entries: InterpretedNote[];
  suggestedConstraints: Constraint[];
  wheelchairGuestIds?: string[];
  provider?: 'bedrock' | 'deterministic';
  fallbackReason?: string;
  plan?: SeatingPlan;
}

export interface ValidationIssue {
  code: string;
  severity: 'error' | 'warning';
  category: 'structure' | 'reference' | 'capacity' | 'accessibility' | 'conflict' | 'note';
  message: string;
  guestIds?: string[];
  tableIds?: string[];
  ruleIds?: string[];
  suggestion?: string;
}

export interface ValidationReport {
  valid: boolean;
  feasible: boolean;
  canSolve: boolean;
  totalGuests: number;
  totalSeats: number;
  seatSurplus: number;
  wheelchairGuests: number;
  accessibleTables: number;
  accessibleSeats: number;
  seniorGuests: number;
  draughtFreeSeats: number;
  warmSeats: number;
  vipSeats: number;
  activeRuleCount: number;
  hardRuleCount: number;
  softRuleCount: number;
  errors: ValidationIssue[];
  warnings: ValidationIssue[];
  unparsedNotes?: InterpretedNote[];
}

export interface PenaltyConfig {
  capacityOverflow: number;
  wheelchairMismatch: number;
  mustSeparateViolation: number;
  pinViolation: number;
  keepTogetherHardWeight?: number;
  familySplitPenalty: number;
  familyCohesionPenalty: number;
  keepTogetherPenalty: number;
  seniorDraughtPenalty: number;
  zonePreferencePenalty: number;
  moveDisruptionPenalty: number;
}

export interface Violation {
  code: string;
  severity: Severity;
  message: string;
  tableId?: string;
  groupId?: string;
  guestIds?: string[];
  constraintId?: string;
  penalty: number;
}

export interface GuestMove {
  guestId: string;
  guestName: string;
  fromTableId?: string;
  toTableId: string;
  reason?: string;
}

export interface DisruptionReport {
  baseVersion: number;
  previousSeated: number;
  movedCount: number;
  newlyAddedCount: number;
  churnPercent: number;
  movedGuests?: GuestMove[];
}

export interface SolverMetrics {
  totalPenalty: number;
  hardPenalty: number;
  softPenalty: number;
  hardViolationCount: number;
  softRelaxedCount: number;
  feasible: boolean;
  executionTimeMs: number;
  disruptionCount: number;
  newlySeatedCount: number;
  familiesTogether: number;
  familiesTotal: number;
  seatsUsed: number;
  seatsCapacity: number;
  iterations: number;
  timedOut: boolean;
}

export interface SeatingPlan {
  id: string;
  name: string;
  version: number;
  isDemo?: boolean;
  settings?: PlanSettings;
  guests: Guest[];
  groups: Group[];
  tables: Table[];
  constraints: Constraint[];
  interpretedNotes?: InterpretedNote[];
  infeasibilityReasons?: string[];
  penaltyConfig: PenaltyConfig;
  assignments: Record<string, string>;
  tableGuests: Record<string, string[]>;
  metrics?: SolverMetrics;
  violations?: Violation[];
  disruption?: DisruptionReport;
  lastJobId?: string;
  createdAt: string;
  updatedAt: string;
}

export interface PlanSummary {
  id: string;
  name: string;
  version: number;
  isDemo?: boolean;
  guestCount: number;
  tableCount: number;
  groupCount: number;
  lastJobId?: string;
  metrics?: SolverMetrics;
  createdAt: string;
  updatedAt: string;
}

export interface CreatePlanRequest {
  id?: string;
  name: string;
  settings?: PlanSettings;
  guests?: Guest[];
  groups?: Group[];
  tables?: Table[];
  constraints?: Constraint[];
  penaltyConfig?: Partial<PenaltyConfig>;
}

export interface UpdatePlanRequest {
  expectedVersion?: number;
  name?: string;
  settings?: PlanSettings;
  guests?: Guest[];
  replaceGuests?: boolean;
  groups?: Group[];
  replaceGroups?: boolean;
  tables?: Table[];
  replaceTables?: boolean;
  constraints?: Constraint[];
  replaceConstraints?: boolean;
}

export interface PlanMetricsResponse {
  planId: string;
  version: number;
  metrics?: SolverMetrics;
  violations?: Violation[];
  infeasibilityReasons?: string[];
  disruption?: DisruptionReport;
  validation: ValidationReport;
}

export interface SolveJob {
  jobId: string;
  planId: string;
  status: JobStatus;
  progress: number;
  mode: SolveMode;
  baseVersion: number;
  resultVersion?: number;
  timeBudgetMs: number;
  metrics?: SolverMetrics;
  errorCode?: string;
  errorMessage?: string;
  createdAt: string;
  startedAt?: string;
  completedAt?: string;
}

export interface SeedRequest {
  name?: string;
  guestCount: number;
  tableCapacity: number;
  autoSolve?: boolean;
  timeBudgetMs?: number;
}

export interface SeedResponse {
  planId: string;
  version: number;
  plan: SeatingPlan;
  jobId?: string;
  job?: SolveJob;
}

export interface RSVPRequest {
  expectedVersion?: number;
  guests?: Guest[];
  groups?: Group[];
  constraints?: Constraint[];
  timeBudgetMs?: number;
}

export interface RSVPResponse {
  jobId: string;
  planId: string;
  version: number;
  job: SolveJob;
  plan: SeatingPlan;
}
