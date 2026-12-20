import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from '../App';
import { CSVImportModal } from '../components/CSVImportModal';
import { GuestManager } from '../components/GuestManager';
import { SeatingRulesManager } from '../components/SeatingRulesManager';
import { GenerateStage } from '../components/GenerateStage';
import type { SeatingPlan, ValidationReport } from '../types/domain';

function makePlan(overrides?: Partial<SeatingPlan>): SeatingPlan {
  return {
    id: 'plan_real_1',
    name: 'Meera & Kabir Reception',
    version: 1,
    isDemo: false,
    settings: { seniorAvoidDraught: true, familyGroupingMode: 'soft' },
    guests: [
      {
        id: 'g1',
        name: 'Ramesh Kulkarni',
        groupId: 'grp_1',
        ageCategory: 'senior',
        isSenior: true,
        requiresWheelchair: true,
        avoidDraught: true,
        preferredZone: 'warm',
        specialAssistance: 'Wide aisle',
        notes: 'Keep away from AC vent',
      },
      {
        id: 'g2',
        name: 'Suresh Kulkarni',
        groupId: 'grp_1',
        ageCategory: 'adult',
        isSenior: false,
        requiresWheelchair: false,
        avoidDraught: false,
      },
    ],
    groups: [{ id: 'grp_1', name: 'Kulkarni Family', priority: 1, strictTogether: false }],
    tables: [
      {
        id: 't1',
        label: 'Table A',
        capacity: 4,
        zone: 'warm',
        wheelchairAccessible: true,
        nearDoorOrDraught: false,
      },
    ],
    constraints: [],
    penaltyConfig: {
      capacityOverflow: 10000,
      wheelchairMismatch: 12000,
      mustSeparateViolation: 15000,
      pinViolation: 10000,
      familySplitPenalty: 60,
      familyCohesionPenalty: 80,
      keepTogetherPenalty: 70,
      seniorDraughtPenalty: 75,
      zonePreferencePenalty: 45,
      moveDisruptionPenalty: 150,
    },
    assignments: {},
    tableGuests: {},
    createdAt: '2026-12-19T00:00:00Z',
    updatedAt: '2026-12-19T00:00:00Z',
    ...overrides,
  };
}

function makeReport(overrides?: Partial<ValidationReport>): ValidationReport {
  return {
    valid: true,
    feasible: true,
    canSolve: true,
    totalGuests: 2,
    totalSeats: 4,
    seatSurplus: 2,
    wheelchairGuests: 1,
    accessibleTables: 1,
    accessibleSeats: 4,
    seniorGuests: 1,
    draughtFreeSeats: 4,
    warmSeats: 4,
    vipSeats: 0,
    activeRuleCount: 0,
    hardRuleCount: 0,
    softRuleCount: 0,
    errors: [],
    warnings: [],
    ...overrides,
  };
}

describe('App initial load & backend submission', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it('does NOT auto-seed demo data when backend has no plans', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/plans')) {
        return new Response(JSON.stringify({ plans: [], count: 0 }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      throw new Error(`Unexpected fetch: ${url}`);
    });
    vi.stubGlobal('fetch', fetchMock);

    render(<App />);
    expect(await screen.findByText(/Create Your Wedding Seating Event/i)).toBeInTheDocument();
    expect(fetchMock.mock.calls.some(([u]) => String(u).includes('/api/seed'))).toBe(false);
  });

  it('creates a real event, adds a guest, and sends real guest payload to backend', async () => {
    const user = userEvent.setup();
    let createdPlan = makePlan({ guests: [], groups: [], tables: [] });
    const postBodies: Array<{ url: string; method: string; body: unknown }> = [];

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? 'GET';
      const body = init?.body ? JSON.parse(String(init.body)) : undefined;
      if (method !== 'GET') postBodies.push({ url, method, body });

      if (url.endsWith('/api/plans') && method === 'GET') {
        const list = postBodies.some((c) => c.url.endsWith('/api/plans') && c.method === 'POST')
          ? [{ id: createdPlan.id, name: createdPlan.name, version: createdPlan.version, guestCount: createdPlan.guests.length, tableCount: 0, groupCount: 0, createdAt: createdPlan.createdAt, updatedAt: createdPlan.updatedAt }]
          : [];
        return new Response(JSON.stringify({ plans: list, count: list.length }), { status: 200 });
      }
      if (url.endsWith('/api/plans') && method === 'POST') {
        createdPlan = { ...createdPlan, name: body.name, version: 1 };
        return new Response(JSON.stringify(createdPlan), { status: 201 });
      }
      if (url.endsWith(`/api/plans/${createdPlan.id}/validate`)) {
        return new Response(JSON.stringify(makeReport({ totalGuests: createdPlan.guests.length })), { status: 200 });
      }
      if (url.endsWith(`/api/plans/${createdPlan.id}/guests`) && method === 'POST') {
        const savedGuest = { ...body, id: 'gst_real_1' };
        createdPlan = { ...createdPlan, version: createdPlan.version + 1, guests: [...createdPlan.guests, savedGuest] };
        return new Response(JSON.stringify({ guest: savedGuest, plan: createdPlan }), { status: 201 });
      }
      return new Response(JSON.stringify({}), { status: 200 });
    });
    vi.stubGlobal('fetch', fetchMock);

    render(<App />);
    const eventInput = await screen.findByLabelText(/Event name/i);
    await user.type(eventInput, 'Anita & Vikram Reception');
    await user.click(screen.getByRole('button', { name: /Create Event/i }));

    const addBtn = await screen.findByRole('button', { name: /Add First Guest/i });
    await user.click(addBtn);

    await user.type(screen.getByLabelText(/Full name/i), 'Ramesh Kulkarni');
    await user.click(screen.getByRole('button', { name: /Senior/i }));
    await user.click(screen.getByRole('button', { name: /Wheelchair access/i }));
    await user.selectOptions(screen.getByLabelText(/Preferred zone/i), 'warm');
    await user.type(screen.getByLabelText(/Special assistance/i), 'Wide aisle');
    await user.type(screen.getByLabelText(/Additional instructions/i), 'Needs easy access');
    const dialog = screen.getByRole('dialog', { name: /Add Guest/i });
    await user.click(within(dialog).getByRole('button', { name: /^Add Guest$/i }));

    await waitFor(() => {
      expect(screen.getByText('Ramesh Kulkarni')).toBeInTheDocument();
    });

    const guestCall = postBodies.find((c) => c.url.endsWith('/guests') && c.method === 'POST');
    expect(guestCall).toBeDefined();
    expect(guestCall?.body).toMatchObject({
      name: 'Ramesh Kulkarni',
      ageCategory: 'senior',
      isSenior: true,
      requiresWheelchair: true,
      avoidDraught: true,
      preferredZone: 'warm',
      specialAssistance: 'Wide aisle',
      notes: 'Needs easy access',
    });
    expect(postBodies.some((c) => c.url.includes('/api/seed'))).toBe(false);
  });
});

describe('GuestManager editing & SeatingRulesManager constraints', () => {
  it('opens edit modal with existing guest details and submits edited guest fields', async () => {
    const user = userEvent.setup();
    const onSaveGuest = vi.fn(async () => {});

    render(
      <GuestManager
        plan={makePlan()}
        busy={false}
        onRenameEvent={async () => {}}
        onSaveGuest={onSaveGuest}
        onDeleteGuest={async () => {}}
        onSaveGroup={async () => {}}
        onDeleteGroup={async () => {}}
        onToggleGroupStrict={async () => {}}
        onImportCSV={async () => {}}
        onNext={() => {}}
      />,
    );

    await user.click(screen.getByRole('button', { name: 'Edit Ramesh Kulkarni' }));
    const nameInput = screen.getByLabelText(/Full name/i);
    await user.clear(nameInput);
    await user.type(nameInput, 'Ramesh K. Kulkarni');
    await user.click(screen.getByRole('button', { name: /Save Changes/i }));

    expect(onSaveGuest).toHaveBeenCalledTimes(1);
    expect(onSaveGuest).toHaveBeenCalledWith(
      expect.objectContaining({
        id: 'g1',
        name: 'Ramesh K. Kulkarni',
        requiresWheelchair: true,
        preferredZone: 'warm',
      }),
      undefined,
    );
  });

  it('lets users select two guests with searchable checkboxes and create a must-separate constraint', async () => {
    const user = userEvent.setup();
    const onAddConstraint = vi.fn(async () => {});

    render(
      <SeatingRulesManager
        plan={makePlan()}
        busy={false}
        onUpdateSettings={async () => {}}
        onAddConstraint={onAddConstraint}
        onToggleConstraint={async () => {}}
        onDeleteConstraint={async () => {}}
        onScanNotes={async () => ({ entries: [], suggestedConstraints: [] })}
        onApplyNotes={async () => {}}
        onAcknowledgeNote={async () => null}
        onBack={() => {}}
        onNext={() => {}}
      />,
    );

    await user.click(screen.getByRole('button', { name: /Must sit separately/i }));
    await user.click(screen.getByRole('checkbox', { name: /Ramesh Kulkarni/i }));
    await user.click(screen.getByRole('checkbox', { name: /Suresh Kulkarni/i }));
    await user.type(screen.getByLabelText(/Reason/i), 'Keep apart');
    await user.click(screen.getByRole('button', { name: /Add Seating Rule/i }));

    expect(onAddConstraint).toHaveBeenCalledWith(
      expect.objectContaining({
        type: 'must_separate',
        severity: 'hard',
        guestIds: ['g1', 'g2'],
        reason: 'Keep apart',
        active: true,
      }),
    );
  });

  it('disables Generate Seating button when validation is infeasible', () => {
    const { rerender } = render(
      <GenerateStage
        plan={makePlan()}
        validation={makeReport({
          canSolve: false,
          feasible: false,
          errors: [
            {
              code: 'INSUFFICIENT_CAPACITY',
              severity: 'error',
              category: 'capacity',
              message: 'Not enough seats',
            },
          ],
        })}
        activeJob={null}
        busy={false}
        onGenerate={async () => {}}
        onBack={() => {}}
      />,
    );

    expect(screen.getByRole('button', { name: /Generate Seating/i })).toBeDisabled();

    rerender(
      <GenerateStage
        plan={makePlan()}
        validation={makeReport({ canSolve: true, feasible: true })}
        activeJob={null}
        busy={false}
        onGenerate={async () => {}}
        onBack={() => {}}
      />,
    );

    expect(screen.getByRole('button', { name: /Generate Seating/i })).toBeEnabled();
  });

  it('flags unresolved CSV reference and maps it to a real registered guest', async () => {
    const user = userEvent.setup();
    const onConfirm = vi.fn();

    render(
      <CSVImportModal
        existingGuests={[{ id: 'g_suresh', name: 'Suresh Kulkarni', requiresWheelchair: false, isSenior: false }]}
        submitting={false}
        onClose={() => {}}
        onConfirm={onConfirm}
      />,
    );

    const textarea = screen.getByLabelText(/Or paste CSV text/i);
    await user.type(textarea, 'name,mustSitWith\nKavita Nair,Sures');
    await user.click(screen.getByRole('button', { name: /Preview parsed rows/i }));

    expect(screen.getByText(/1 unresolved/i)).toBeInTheDocument();
    const mapper = screen.getByLabelText(/Resolve With reference Sures for Kavita Nair/i);
    await user.selectOptions(mapper, 'g_suresh');
    await user.click(screen.getByRole('button', { name: /Save 1 Guest/i }));

    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm.mock.calls[0][0][0]).toMatchObject({
      name: 'Kavita Nair',
      mustSitWithIds: ['g_suresh'],
    });
  });

  it('displays Bedrock interpreter badge and lets users acknowledge unsupported notes', async () => {
    const user = userEvent.setup();
    const onAck = vi.fn(async () => ({
      provider: 'bedrock' as const,
      suggestedConstraints: [],
      entries: [
        {
          id: 'n1',
          guestId: 'g1',
          guestName: 'Ramesh Kulkarni',
          sourceText: 'vegan meal',
          status: 'acknowledged' as const,
          summary: 'Marked informational only — not enforced by solver.',
        },
      ],
    }));

    render(
      <SeatingRulesManager
        plan={makePlan()}
        busy={false}
        onUpdateSettings={async () => {}}
        onAddConstraint={async () => {}}
        onToggleConstraint={async () => {}}
        onDeleteConstraint={async () => {}}
        onScanNotes={async () => ({
          provider: 'bedrock',
          suggestedConstraints: [],
          entries: [
            {
              id: 'n1',
              guestId: 'g1',
              guestName: 'Ramesh Kulkarni',
              sourceText: 'vegan meal',
              status: 'unsupported',
              summary: 'Dietary note only',
            },
          ],
        })}
        onApplyNotes={async () => {}}
        onAcknowledgeNote={onAck}
        onBack={() => {}}
        onNext={() => {}}
      />,
    );

    await user.click(screen.getByRole('button', { name: /Analyze Guest Notes/i }));
    expect(await screen.findByText(/Amazon Bedrock \(Converse\)/i)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Mark Informational Only/i }));
    expect(onAck).toHaveBeenCalledWith('g1', 'vegan meal');
    expect(await screen.findByText(/Informational only \(not enforced\)/i)).toBeInTheDocument();
  });
});
