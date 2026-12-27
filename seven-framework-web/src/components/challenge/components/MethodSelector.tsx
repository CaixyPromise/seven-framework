import { Button } from 'antd';
import { resolveStepIcon, resolveStepLabel, type ChallengeStep } from '../challenge.types';

export function MethodSelector({ steps, onSelect }: {
  steps: ChallengeStep[];
  onSelect: (id: string) => void;
}) {
  return (
    <div style={{ display: 'grid', gap: 8 }}>
      {steps.map(({ stepIdentifier, challengeType }) => stepIdentifier && (
        <Button key={stepIdentifier} size="large" icon={resolveStepIcon(challengeType)}
          style={{ justifyContent: 'flex-start', height: 46, fontSize: 14 }}
          onClick={() => onSelect(stepIdentifier)}>
          {resolveStepLabel(challengeType)}
        </Button>
      ))}
    </div>
  );
}
