/** @param {import('@/api/challengeController').StartChallengeResponse} data */
export function snapshot(data, now = Date.now()) {
  return {
    ...data,
    steps: (data.steps ?? []).map((step) => ({
      ...step,
      retryAt: deadline(now, step.cooldownSeconds),
      resendAt: deadline(now, step.userInterfaceHints?.resendCooldownSeconds),
    })),
  };
}

/** @param {number} now @param {unknown} seconds */
export function deadline(now, seconds) {
  return typeof seconds === 'number' && Number.isFinite(seconds) && seconds > 0
    ? now + seconds * 1000 : 0;
}

/** @param {ReturnType<typeof snapshot> | null} session @param {string | undefined} selected */
export function activeMethods(session, selected, supportsPasskey = true) {
  const eligible = session?.steps.filter(
    (step) => step.stepIdentifier && step.stepState === 'IN_PROGRESS',
  ) ?? [];
  const availableSteps = supportsPasskey ? eligible : eligible.filter(
    (step) => !step.challengeType?.startsWith('WEBAUTHN_'),
  );
  const currentStep = availableSteps.find((step) => step.stepIdentifier === selected)
    ?? availableSteps.find((step) => step.stepIdentifier === session?.recommendedStepIdentifier)
    ?? availableSteps[0] ?? null;
  return { availableSteps, currentStep };
}

/** @param {{code?: number, message?: string, data?: {challengeState?: string}} | undefined} payload */
export function isExpired(payload) {
  return payload?.code === 40400 || payload?.data?.challengeState === 'EXPIRED'
    || /挑战已过期|挑战状态不可继续/.test(payload?.message ?? '');
}
