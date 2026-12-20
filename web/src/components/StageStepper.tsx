import {
  CheckCircle2,
  ClipboardCheck,
  LayoutGrid,
  Play,
  Scale,
  Table2,
  Users,
  AlertTriangle,
} from 'lucide-react';

export type WorkflowStage = 'event' | 'tables' | 'rules' | 'validation' | 'generate' | 'results';

interface StageStepperProps {
  activeStage: WorkflowStage;
  onSelectStage: (stage: WorkflowStage) => void;
  guestCount: number;
  tableCount: number;
  ruleCount: number;
  hasErrors: boolean;
  canSolve: boolean;
  hasResults: boolean;
  disabled?: boolean;
}

export function StageStepper({
  activeStage,
  onSelectStage,
  guestCount,
  tableCount,
  ruleCount,
  hasErrors,
  canSolve,
  hasResults,
  disabled,
}: StageStepperProps) {
  const steps: Array<{
    id: WorkflowStage;
    num: number;
    label: string;
    meta: string;
    icon: React.ReactNode;
    statusTone?: 'ok' | 'err' | 'muted';
  }> = [
    {
      id: 'event',
      num: 1,
      label: 'Event Setup',
      meta: `${guestCount} guest${guestCount === 1 ? '' : 's'}`,
      icon: <Users size={15} />,
      statusTone: guestCount > 0 ? 'ok' : 'muted',
    },
    {
      id: 'tables',
      num: 2,
      label: 'Table Setup',
      meta: `${tableCount} table${tableCount === 1 ? '' : 's'}`,
      icon: <Table2 size={15} />,
      statusTone: tableCount > 0 ? 'ok' : 'muted',
    },
    {
      id: 'rules',
      num: 3,
      label: 'Seating Rules',
      meta: `${ruleCount} rule${ruleCount === 1 ? '' : 's'}`,
      icon: <Scale size={15} />,
      statusTone: 'muted',
    },
    {
      id: 'validation',
      num: 4,
      label: 'Validation',
      meta: hasErrors ? 'Issues found' : canSolve ? 'Ready' : 'Pending',
      icon: hasErrors ? <AlertTriangle size={15} /> : canSolve ? <CheckCircle2 size={15} /> : <ClipboardCheck size={15} />,
      statusTone: hasErrors ? 'err' : canSolve ? 'ok' : 'muted',
    },
    {
      id: 'generate',
      num: 5,
      label: 'Generate Seating',
      meta: canSolve ? 'Run solver' : 'Validate first',
      icon: <Play size={15} />,
      statusTone: canSolve ? 'ok' : 'muted',
    },
    {
      id: 'results',
      num: 6,
      label: 'Seating Results',
      meta: hasResults ? 'View plan' : 'No plan yet',
      icon: <LayoutGrid size={15} />,
      statusTone: hasResults ? 'ok' : 'muted',
    },
  ];

  return (
    <nav className="glass-card stepper-bar" aria-label="Seating workflow stages">
      {steps.map((step) => {
        const isActive = activeStage === step.id;
        return (
          <button
            key={step.id}
            type="button"
            disabled={disabled}
            aria-current={isActive ? 'step' : undefined}
            className={`stepper-item ${isActive ? 'stepper-item-active' : ''} ${step.statusTone === 'err' ? 'stepper-item-error' : ''}`}
            onClick={() => onSelectStage(step.id)}
          >
            <span className={`stepper-num ${step.statusTone === 'ok' ? 'stepper-num-ok' : ''} ${step.statusTone === 'err' ? 'stepper-num-err' : ''}`}>
              {step.icon}
            </span>
            <span className="stepper-text">
              <span className="stepper-label">
                {step.num}. {step.label}
              </span>
              <span className="stepper-meta">{step.meta}</span>
            </span>
          </button>
        );
      })}
    </nav>
  );
}
